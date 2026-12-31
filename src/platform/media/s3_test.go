package media

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakeS3 is enough of S3 (path-style PUT, GET, DELETE) for the store.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	types   map[string]string
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
		http.Error(w, "unsigned", http.StatusForbidden)
		return
	}
	switch r.Method {
	case http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		f.objects[r.URL.Path] = b
		f.types[r.URL.Path] = r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		b, ok := f.objects[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`<Error><Code>NoSuchKey</Code></Error>`))
			return
		}
		_, _ = w.Write(b)
	case http.MethodDelete:
		delete(f.objects, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}
}

func TestParseS3URL(t *testing.T) {
	l, err := ParseS3URL("s3://vidhya-media/prod", "")
	require.NoError(t, err)
	require.Equal(t, S3Location{Bucket: "vidhya-media", Prefix: "prod", Region: "ap-south-1"}, l)
	l, err = ParseS3URL("https://vidhya-media.s3.eu-west-1.amazonaws.com/a/b/", "")
	require.NoError(t, err)
	require.Equal(t, S3Location{Bucket: "vidhya-media", Prefix: "a/b", Region: "eu-west-1"}, l)
	for _, bad := range []string{"http://x.s3.ap-south-1.amazonaws.com", "https://example.com/x", "s3://", "s3://UPPER", "s3://b/../x", "ftp://b"} {
		_, err := ParseS3URL(bad, "")
		require.Error(t, err, bad)
	}
}

func TestStore_S3OnAndOff(t *testing.T) {
	fake := &fakeS3{objects: map[string][]byte{}, types: map[string]string{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	root := t.TempDir()
	s, err := NewStore(root)
	require.NoError(t, err)

	// Off: a file written to disk.
	diskKey, _, _, err := s.Put("videos", "disk0000-0001", bytes.NewReader(mp4(3000)), 10_000, SniffVideo)
	require.NoError(t, err)
	require.False(t, IsRemote(diskKey))
	require.NoError(t, s.EnableS3(ctx, S3Config{URL: ""}), "an empty URL keeps the disk")
	require.False(t, s.UsesS3())

	// On: new uploads go to S3; the local copy is removed.
	require.NoError(t, s.EnableS3(ctx, S3Config{URL: "s3://vidhya-media/school-files", Endpoint: srv.URL, AccessKey: "test", SecretKey: "test"}))
	require.True(t, s.UsesS3())
	require.Equal(t, "s3://vidhya-media/school-files", s.Location())
	key, kind, size, err := s.Put("videos", "abcdefgh-5555", bytes.NewReader(mp4(4000)), 10_000, SniffVideo)
	require.NoError(t, err)
	require.Equal(t, "s3:videos/abcdefgh-5555.mp4", key)
	require.Equal(t, "video/mp4", kind.Mime)
	require.EqualValues(t, 4000, size)
	require.Len(t, fake.objects["/vidhya-media/school-files/videos/abcdefgh-5555.mp4"], 4000)
	require.Equal(t, "video/mp4", fake.types["/vidhya-media/school-files/videos/abcdefgh-5555.mp4"])
	_, err = os.Stat(filepath.Join(root, "videos", "abcdefgh-5555.mp4"))
	require.True(t, os.IsNotExist(err), "no copy left on disk")

	// Both are still readable: the old one from disk, the new one from S3.
	f, _, err := s.Open(ctx, diskKey)
	require.NoError(t, err)
	_ = f.Close()
	f, _, err = s.Open(ctx, key)
	require.NoError(t, err)
	b, _ := io.ReadAll(f)
	require.Len(t, b, 4000)

	// A signed, short-lived address for the browser.
	u, err := s.RemoteURL(ctx, key, "video/mp4", 5*time.Minute)
	require.NoError(t, err)
	require.Contains(t, u, srv.URL+"/vidhya-media/school-files/videos/abcdefgh-5555.mp4")
	require.Contains(t, u, "X-Amz-Signature=")
	require.Contains(t, u, "X-Amz-Expires=300")
	_, err = s.RemoteURL(ctx, diskKey, "video/mp4", time.Minute)
	require.Error(t, err, "a disk file has no S3 address")
	_, err = s.RemoteURL(ctx, "s3:../../etc/passwd", "video/mp4", time.Minute)
	require.Error(t, err)

	// A bad file never reaches S3.
	_, _, _, err = s.Put("videos", "abcdefgh-6666", strings.NewReader("<html>"), 10_000, SniffVideo)
	require.ErrorIs(t, err, ErrBadType)
	require.Len(t, fake.objects, 1)

	require.NoError(t, s.Delete(key))
	require.Empty(t, fake.objects)

	// Off again: S3 files cannot be read, disk files still can.
	off, err := NewStore(root)
	require.NoError(t, err)
	_, _, err = off.Open(ctx, "s3:videos/abcdefgh-7777.mp4")
	require.Error(t, err)
	f, _, err = off.Open(ctx, diskKey)
	require.NoError(t, err)
	_ = f.Close()
}

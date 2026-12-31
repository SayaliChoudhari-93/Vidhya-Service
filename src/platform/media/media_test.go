package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func mp4(n int) []byte {
	b := make([]byte, n)
	copy(b, []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
	return b
}

func TestStore_PutOpenDelete(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	key, kind, size, err := s.Put("videos", "abcdefgh-1234", bytes.NewReader(mp4(4000)), 10_000, SniffVideo)
	require.NoError(t, err)
	require.Equal(t, "videos/abcdefgh-1234.mp4", key)
	require.Equal(t, "video/mp4", kind.Mime)
	require.EqualValues(t, 4000, size)
	f, _, err := s.Open(context.Background(), key)
	require.NoError(t, err)
	n, _ := f.Seek(0, io.SeekEnd)
	require.EqualValues(t, 4000, n)
	_ = f.Close()
	require.NoError(t, s.Delete(key))
	require.NoError(t, s.Delete(key))

	_, _, _, err = s.Put("videos", "abcdefgh-1235", bytes.NewReader(mp4(20_000)), 10_000, SniffVideo)
	require.True(t, errors.Is(err, ErrTooLarge))
	_, _, _, err = s.Put("videos", "abcdefgh-1236", strings.NewReader("<html>not a video</html>"), 10_000, SniffVideo)
	require.True(t, errors.Is(err, ErrBadType))
	_, _, _, err = s.Put("videos", "../../etc", bytes.NewReader(mp4(100)), 10_000, SniffVideo)
	require.Error(t, err)
	_, _, err = s.Open(context.Background(), "../x.mp4")
	require.Error(t, err)
}

func TestSigner(t *testing.T) {
	s := NewSigner("secret")
	now := time.Unix(1_000_000, 0)
	tok := s.Sign(Claims{VideoID: "v1", UserID: "u1", SchoolID: "s1", Expires: now.Add(time.Hour).Unix()})
	c, err := s.Verify(tok, now)
	require.NoError(t, err)
	require.Equal(t, "u1", c.UserID)
	_, err = s.Verify(tok, now.Add(2*time.Hour))
	require.Error(t, err, "expired")
	_, err = NewSigner("other").Verify(tok, now)
	require.Error(t, err, "another key")
	p, sig, _ := strings.Cut(tok, ".")
	forged := s.Sign(Claims{VideoID: "v1", UserID: "u2", SchoolID: "s1", Expires: now.Add(time.Hour).Unix()})
	fp, _, _ := strings.Cut(forged, ".")
	_, err = s.Verify(fp+"."+sig, now)
	require.Error(t, err, "claims swapped under an old signature")
	_, err = s.Verify(p, now)
	require.Error(t, err)
}

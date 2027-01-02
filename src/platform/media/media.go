// Package media stores uploaded files (lesson videos, syllabus PDFs) under
// server-chosen names, and signs short-lived play links for videos.
//
// Files never get a public URL. A video is played through a link signed
// for one user and one video that expires (Signer); the handler checks the
// user may still watch it on every request.
package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ErrTooLarge is returned when an upload passes the size limit.
var ErrTooLarge = errors.New("media: file too large")

// ErrBadType is returned when the bytes are not of an allowed type.
var ErrBadType = errors.New("media: file type not allowed")

// keyRe is the only shape a storage key may take: no "..", no slashes
// beyond one folder, so a key can never leave the root.
var keyRe = regexp.MustCompile(`^[a-z]+/[A-Za-z0-9-]{8,64}\.(mp4|webm|pdf)$`)

// Store keeps files on a disk folder, or in S3 once EnableS3 is called.
type Store struct {
	root string
	s3   *s3Backend
}

// NewStore uses root (created if missing).
func NewStore(root string) (*Store, error) {
	if root == "" {
		return nil, errors.New("media: no folder configured")
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	return &Store{root: root}, nil
}

func (s *Store) path(key string) (string, error) {
	if !keyRe.MatchString(key) {
		return "", fmt.Errorf("media: bad key")
	}
	return filepath.Join(s.root, filepath.FromSlash(key)), nil
}

// Sniffed is what the first bytes of a file say it is.
type Sniffed struct{ Mime, Ext string }

// SniffVideo accepts MP4 (ISO base media "ftyp") and WebM (EBML).
func SniffVideo(head []byte) (Sniffed, error) {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		return Sniffed{"video/mp4", "mp4"}, nil
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		return Sniffed{"video/webm", "webm"}, nil
	}
	return Sniffed{}, ErrBadType
}

// SniffPDF accepts PDF.
func SniffPDF(head []byte) (Sniffed, error) {
	if bytes.HasPrefix(head, []byte("%PDF-")) {
		return Sniffed{"application/pdf", "pdf"}, nil
	}
	return Sniffed{}, ErrBadType
}

// Put writes r under folder/name.<ext>, where ext comes from the content
// (sniff), never from the client. It stops at max bytes. The file appears
// only once complete (written to a temporary name, then renamed).
func (s *Store) Put(folder, name string, r io.Reader, max int64, sniff func([]byte) (Sniffed, error)) (key string, kind Sniffed, size int64, err error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", Sniffed{}, 0, fmt.Errorf("media: read: %w", err)
	}
	head = head[:n]
	if kind, err = sniff(head); err != nil {
		return "", Sniffed{}, 0, err
	}
	key = folder + "/" + name + "." + kind.Ext
	p, err := s.path(key)
	if err != nil {
		return "", Sniffed{}, 0, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return "", Sniffed{}, 0, fmt.Errorf("media: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
	if err != nil {
		return "", Sniffed{}, 0, fmt.Errorf("media: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	written, err := io.Copy(tmp, io.LimitReader(io.MultiReader(bytes.NewReader(head), r), max+1))
	if err != nil {
		return "", Sniffed{}, 0, fmt.Errorf("media: write: %w", err)
	}
	if written > max {
		err = ErrTooLarge
		return "", Sniffed{}, 0, err
	}
	if err = tmp.Sync(); err != nil {
		return "", Sniffed{}, 0, fmt.Errorf("media: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return "", Sniffed{}, 0, fmt.Errorf("media: %w", err)
	}
	if err = os.Rename(tmp.Name(), p); err != nil {
		return "", Sniffed{}, 0, fmt.Errorf("media: %w", err)
	}
	if s.s3 != nil {
		remote, uerr := s.toS3(key, p, kind.Mime)
		if uerr != nil {
			_ = os.Remove(p)
			return "", Sniffed{}, 0, uerr
		}
		return remote, kind, written, nil
	}
	return key, kind, written, nil
}

// ReadSeekCloser is an opened stored file.
type ReadSeekCloser interface {
	io.ReadSeeker
	io.Closer
}

type nopCloser struct{ io.ReadSeeker }

func (nopCloser) Close() error { return nil }

// Open opens a stored file for reading (it supports Seek, for ranges).
// An S3 file is read whole into memory: use RemoteURL for large ones.
func (s *Store) Open(ctx context.Context, key string) (ReadSeekCloser, time.Time, error) {
	plain, remote := splitKey(key)
	if remote {
		if !keyRe.MatchString(plain) {
			return nil, time.Time{}, fmt.Errorf("media: bad key")
		}
		r, mod, err := s.readS3(ctx, plain)
		if err != nil {
			return nil, time.Time{}, err
		}
		return nopCloser{r}, mod, nil
	}
	p, err := s.path(key)
	if err != nil {
		return nil, time.Time{}, err
	}
	f, err := os.Open(p) //nolint:gosec // p is built from a validated key under root
	if err != nil {
		return nil, time.Time{}, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, time.Time{}, err
	}
	return f, st.ModTime(), nil
}

// Delete removes a stored file; a missing file is not an error.
func (s *Store) Delete(key string) error {
	if plain, remote := splitKey(key); remote {
		if !keyRe.MatchString(plain) {
			return fmt.Errorf("media: bad key")
		}
		return s.deleteS3(plain)
	}
	p, err := s.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("media: %w", err)
	}
	return nil
}

// Claims is what a play link carries.
type Claims struct {
	VideoID  string `json:"v"`
	UserID   string `json:"u"`
	SchoolID string `json:"s"`
	Expires  int64  `json:"e"`
	// Bind is BindHash of the play cookie set in the browser that asked
	// for the link: the link streams only with that cookie, so a copied
	// link does not play in another browser or device.
	Bind string `json:"b"`
}

// BindHash is what a link carries of its browser's play cookie (never the
// cookie itself, so the link alone does not reveal it).
func BindHash(cookie string) string {
	h := sha256.Sum256([]byte("vidhya-play-bind:" + cookie))
	return b64.EncodeToString(h[:])
}

// BindMatches reports, in constant time, whether cookie is the one a link
// was bound to. A link with no binding never matches.
func BindMatches(c Claims, cookie string) bool {
	if c.Bind == "" || cookie == "" {
		return false
	}
	return hmac.Equal([]byte(c.Bind), []byte(BindHash(cookie)))
}

// Signer signs and checks play links (HMAC-SHA256).
type Signer struct{ key []byte }

// NewSigner derives its key from secret, for this purpose only.
func NewSigner(secret string) *Signer {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("vidhya media play link v1"))
	return &Signer{key: m.Sum(nil)}
}

var b64 = base64.RawURLEncoding

// Sign returns a token for c.
func (s *Signer) Sign(c Claims) string {
	body, _ := json.Marshal(c)
	p := b64.EncodeToString(body)
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(p))
	return p + "." + b64.EncodeToString(m.Sum(nil))
}

// Verify checks a token's signature and expiry.
func (s *Signer) Verify(token string, now time.Time) (Claims, error) {
	var c Claims
	p, sig, ok := strings.Cut(token, ".")
	if !ok || len(token) > 600 {
		return c, errors.New("media: malformed link")
	}
	want := hmac.New(sha256.New, s.key)
	want.Write([]byte(p))
	got, err := b64.DecodeString(sig)
	if err != nil || !hmac.Equal(got, want.Sum(nil)) {
		return c, errors.New("media: bad signature")
	}
	body, err := b64.DecodeString(p)
	if err != nil || json.Unmarshal(body, &c) != nil {
		return c, errors.New("media: malformed link")
	}
	if now.Unix() > c.Expires {
		return c, errors.New("media: link expired")
	}
	return c, nil
}

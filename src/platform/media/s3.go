package media

// S3 storage, switched on by MEDIA_S3_URL. With it empty, files stay on the
// server's disk. Each stored key says where its file is ("s3:" prefix for
// S3), so turning S3 on or off never loses a file: new uploads go to the
// current place, and old ones are still read from where they were written.
//
// Credentials are never in Vidhya's configuration: the AWS SDK takes them
// from the server's IAM role (or the standard AWS_* variables).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// s3Prefix marks a key whose file is in S3.
const s3Prefix = "s3:"

// S3Config says which bucket to use. URL is "s3://bucket[/prefix]" or an
// AWS address such as "https://bucket.s3.ap-south-1.amazonaws.com/prefix".
type S3Config struct {
	URL      string
	Region   string // default ap-south-1 (Mumbai)
	Endpoint string // only for S3-compatible stores (MinIO) and tests
	// AccessKey/SecretKey are for tests only; production uses the IAM role.
	AccessKey, SecretKey string
}

// S3Location is a parsed bucket address.
type S3Location struct{ Bucket, Prefix, Region string }

var awsHost = regexp.MustCompile(`^([a-z0-9][a-z0-9.-]{1,61}[a-z0-9])\.s3[.-]([a-z0-9-]+)\.amazonaws\.com$`)
var bucketRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

// ParseS3URL reads MEDIA_S3_URL.
func ParseS3URL(raw, region string) (S3Location, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return S3Location{}, fmt.Errorf("media: MEDIA_S3_URL: %w", err)
	}
	loc := S3Location{Region: region, Prefix: strings.Trim(u.Path, "/")}
	switch u.Scheme {
	case "s3":
		loc.Bucket = u.Host
	case "https":
		m := awsHost.FindStringSubmatch(u.Host)
		if m == nil {
			return S3Location{}, errors.New("media: MEDIA_S3_URL must be s3://bucket/prefix or https://bucket.s3.<region>.amazonaws.com/prefix")
		}
		loc.Bucket = m[1]
		if loc.Region == "" {
			loc.Region = m[2]
		}
	default:
		return S3Location{}, errors.New("media: MEDIA_S3_URL must start with s3:// or https://")
	}
	if !bucketRe.MatchString(loc.Bucket) {
		return S3Location{}, errors.New("media: MEDIA_S3_URL has no valid bucket name")
	}
	if loc.Region == "" {
		loc.Region = "ap-south-1"
	}
	if strings.Contains(loc.Prefix, "..") {
		return S3Location{}, errors.New("media: MEDIA_S3_URL prefix may not contain ..")
	}
	return loc, nil
}

type s3Backend struct {
	client  *s3.Client
	presign *s3.PresignClient
	loc     S3Location
}

func (b *s3Backend) objectKey(key string) string {
	if b.loc.Prefix == "" {
		return key
	}
	return b.loc.Prefix + "/" + key
}

// EnableS3 makes new uploads go to S3. An empty cfg.URL leaves the store on
// disk (the default).
func (s *Store) EnableS3(ctx context.Context, cfg S3Config) error {
	if strings.TrimSpace(cfg.URL) == "" {
		return nil
	}
	loc, err := ParseS3URL(cfg.URL, cfg.Region)
	if err != nil {
		return err
	}
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(loc.Region)}
	if cfg.AccessKey != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, "")))
	}
	ac, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return fmt.Errorf("media: AWS configuration: %w", err)
	}
	client := s3.NewFromConfig(ac, func(o *s3.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
			o.UsePathStyle = true
		}
	})
	s.s3 = &s3Backend{client: client, presign: s3.NewPresignClient(client), loc: loc}
	return nil
}

// UsesS3 reports where new uploads go.
func (s *Store) UsesS3() bool { return s.s3 != nil }

// Location is where new uploads go, for logs ("disk" or "s3://bucket/prefix").
func (s *Store) Location() string {
	if s.s3 == nil {
		return "disk"
	}
	return "s3://" + s.s3.loc.Bucket + "/" + s.s3.loc.Prefix
}

// toS3 moves a finished disk file to S3 and removes the local copy.
func (s *Store) toS3(key, path, mime string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // path is built from a validated key under root
	if err != nil {
		return "", fmt.Errorf("media: %w", err)
	}
	defer func() { _ = f.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	_, err = s.s3.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.s3.loc.Bucket), Key: aws.String(s.s3.objectKey(key)), Body: f,
		ContentType: aws.String(mime), ServerSideEncryption: "AES256",
	})
	if err != nil {
		return "", fmt.Errorf("media: upload to S3: %w", err)
	}
	_ = f.Close()
	_ = os.Remove(path)
	return s3Prefix + key, nil
}

// splitKey says whether a stored key is in S3, and its plain key.
func splitKey(key string) (plain string, remote bool) {
	if strings.HasPrefix(key, s3Prefix) {
		return strings.TrimPrefix(key, s3Prefix), true
	}
	return key, false
}

// IsRemote reports whether key's file is in S3 (play it by RemoteURL).
func IsRemote(key string) bool { _, r := splitKey(key); return r }

// RemoteURL signs a short-lived address for an S3 file, for the browser to
// fetch directly. The caller has already checked the user may read it.
func (s *Store) RemoteURL(ctx context.Context, key, mime string, ttl time.Duration) (string, error) {
	plain, remote := splitKey(key)
	if !remote {
		return "", errors.New("media: not an S3 file")
	}
	if !keyRe.MatchString(plain) {
		return "", errors.New("media: bad key")
	}
	if s.s3 == nil {
		return "", errors.New("media: this file is in S3 but MEDIA_S3_URL is not set")
	}
	req, err := s.s3.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.s3.loc.Bucket), Key: aws.String(s.s3.objectKey(plain)),
		ResponseContentType: aws.String(mime), ResponseContentDisposition: aws.String("inline"),
		ResponseCacheControl: aws.String("private, no-store"),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("media: sign S3 address: %w", err)
	}
	return req.URL, nil
}

// readS3 reads a whole S3 object (used for syllabus PDFs, at most 20 MB).
func (s *Store) readS3(ctx context.Context, plain string) (*bytes.Reader, time.Time, error) {
	if s.s3 == nil {
		return nil, time.Time{}, errors.New("media: this file is in S3 but MEDIA_S3_URL is not set")
	}
	out, err := s.s3.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.s3.loc.Bucket), Key: aws.String(s.s3.objectKey(plain))})
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("media: read from S3: %w", err)
	}
	defer func() { _ = out.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(out.Body, 64<<20))
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("media: read from S3: %w", err)
	}
	mod := time.Now()
	if out.LastModified != nil {
		mod = *out.LastModified
	}
	return bytes.NewReader(b), mod, nil
}

func (s *Store) deleteS3(plain string) error {
	if s.s3 == nil {
		return errors.New("media: this file is in S3 but MEDIA_S3_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, err := s.s3.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.s3.loc.Bucket), Key: aws.String(s.s3.objectKey(plain))})
	return err
}

package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Backend interface {
	PresignPut(context.Context, string, time.Duration) (string, error)
	PresignGet(context.Context, string, time.Duration) (string, error)
	Read(context.Context, string) (io.ReadCloser, error)
	Write(context.Context, string, io.Reader, int64, string) error
	Delete(context.Context, string) error
	List(context.Context, string) ([]string, error)
}
type S3 struct {
	client *minio.Client
	signer *minio.Client
	bucket string
}

// signer uses the external endpoint so browser URLs are signed for their actual host.
func NewS3(endpoint, publicEndpoint, bucket, region, key, secret string) (*S3, error) {
	makeClient := func(endpoint string) (*minio.Client, error) {
		u, err := url.Parse(endpoint)
		if err != nil || u.Host == "" || u.User != nil || u.Path != "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, errors.New("invalid storage endpoint")
		}
		return minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(key, secret, ""), Secure: u.Scheme == "https", Region: region})
	}
	if bucket == "" || key == "" || secret == "" || region == "" {
		return nil, errors.New("storage bucket, region and credentials required")
	}
	client, err := makeClient(endpoint)
	if err != nil {
		return nil, err
	}
	if publicEndpoint == "" {
		publicEndpoint = endpoint
	}
	signer, err := makeClient(publicEndpoint)
	if err != nil {
		return nil, err
	}
	return &S3{client: client, signer: signer, bucket: bucket}, nil
}
func (s *S3) PresignPut(ctx context.Context, key string, ttl time.Duration) (string, error) {
	u, e := s.signer.PresignedPutObject(ctx, s.bucket, key, ttl)
	if e != nil {
		return "", e
	}
	return u.String(), nil
}
func (s *S3) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	u, e := s.signer.PresignedGetObject(ctx, s.bucket, key, ttl, url.Values{"response-content-disposition": []string{"attachment"}})
	if e != nil {
		return "", e
	}
	return u.String(), nil
}
func (s *S3) Read(ctx context.Context, key string) (io.ReadCloser, error) {
	return s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
}
func (s *S3) Write(ctx context.Context, key string, r io.Reader, size int64, mime string) error {
	if size < 1 || size > 50<<20 {
		return errors.New("invalid sealed object size")
	}
	var seeker io.ReadSeeker
	if input, ok := r.(io.ReadSeeker); ok {
		seeker = input
	} else {
		data, err := io.ReadAll(io.LimitReader(r, size+1))
		if err != nil {
			return err
		}
		if int64(len(data)) != size {
			return errors.New("sealed size mismatch")
		}
		seeker = bytes.NewReader(data)
	}
	start, err := seeker.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(seeker, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("sealed size mismatch")
	}
	if _, err := seeker.Seek(start, io.SeekStart); err != nil {
		return err
	}
	// A precomputed SHA256 keeps SigV4 payload integrity while avoiding the
	// optional aws-chunked protocol that some S3-compatible services omit.
	_, err = (minio.Core{Client: s.client}).PutObject(ctx, s.bucket, key, seeker, size, "", hex.EncodeToString(digest.Sum(nil)), minio.PutObjectOptions{ContentType: mime, DisableContentSha256: true})
	return err
}
func (s *S3) Delete(ctx context.Context, key string) error {
	return s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
}

func (s *S3) List(ctx context.Context, prefix string) ([]string, error) {
	var result []string
	listCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	for object := range s.client.ListObjects(listCtx, s.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if object.Err != nil {
			return nil, object.Err
		}
		result = append(result, object.Key)
		if len(result) >= 100 {
			break
		}
	}
	return result, nil
}
func (s *S3) Ready(ctx context.Context) error {
	ok, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("storage bucket unavailable")
	}
	return nil
}

func (s *S3) PresignContent(ctx context.Context, key, name, mime string, preview bool, ttl time.Duration) (string, error) {
	if e := s.AssertPrivate(ctx, key); e != nil {
		return "", e
	}
	disposition := "attachment"
	if preview {
		disposition = "inline"
	}
	u, e := s.signer.PresignedGetObject(ctx, s.bucket, key, ttl, url.Values{"response-content-disposition": {disposition + "; filename*=UTF-8''" + url.PathEscape(name)}, "response-content-type": {mime}})
	if e != nil {
		return "", e
	}
	return u.String(), nil
}

// Both endpoints must refuse anonymous reads. This also detects an object ACL
// or a reverse proxy which accidentally exposes otherwise private bytes.
func (s *S3) AssertPrivate(ctx context.Context, key string) error {
	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, e := s.client.StatObject(checkCtx, s.bucket, key, minio.StatObjectOptions{}); e != nil {
		return ErrAccess
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	seen := map[string]bool{}
	for _, endpoint := range []*url.URL{s.client.EndpointURL(), s.signer.EndpointURL()} {
		u := *endpoint
		u.Path = "/" + s.bucket + "/" + key
		u.RawQuery = ""
		if seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		req, e := http.NewRequestWithContext(checkCtx, "GET", u.String(), nil)
		if e != nil {
			return e
		}
		req.Header.Set("Range", "bytes=0-0")
		response, e := client.Do(req)
		if e != nil {
			return e
		}
		response.Body.Close()
		if response.StatusCode >= 200 && response.StatusCode < 300 {
			return ErrPublicAccess
		}
		if response.StatusCode != 403 && response.StatusCode != 401 {
			return ErrAccess
		}
	}
	return nil
}

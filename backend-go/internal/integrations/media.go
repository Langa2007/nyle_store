package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

const (
	MaxImageBytes    = 10 << 20
	maxUploadCount   = 10
	cloudinaryFolder = "nyle-products"
)

var (
	ErrNotConfigured = errors.New("media upload is not configured")
	ErrInvalidImage  = errors.New("unsupported image upload")
	ErrUploadFailed  = errors.New("media provider upload failed")
)

// MediaUploader stores a validated image and returns its public delivery URL.
type MediaUploader interface {
	Upload(context.Context, string, string, io.Reader) (string, error)
}

// CloudinaryUploader implements the Cloudinary Upload API using server-side
// Basic Authentication. Credentials are never returned to callers or clients.
type CloudinaryUploader struct {
	CloudName string
	APIKey    string
	APISecret string
	Client    *http.Client
	Endpoint  string
}

func (u CloudinaryUploader) Upload(ctx context.Context, filename, contentType string, source io.Reader) (string, error) {
	if strings.TrimSpace(u.CloudName) == "" ||
		strings.TrimSpace(u.APIKey) == "" ||
		strings.TrimSpace(u.APISecret) == "" {
		return "", ErrNotConfigured
	}
	if !supportedImage(filename) {
		return "", ErrInvalidImage
	}

	data, err := io.ReadAll(io.LimitReader(source, MaxImageBytes+1))
	if err != nil {
		return "", fmt.Errorf("read image upload: %w", err)
	}
	if len(data) == 0 || len(data) > MaxImageBytes {
		return "", ErrInvalidImage
	}
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("folder", cloudinaryFolder); err != nil {
		return "", fmt.Errorf("encode upload folder: %w", err)
	}
	fileHeader := make(textproto.MIMEHeader)
	fileHeader.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{
		"name": "file", "filename": filepath.Base(filename),
	}))
	fileHeader.Set("Content-Type", contentType)
	part, err := writer.CreatePart(fileHeader)
	if err != nil {
		return "", fmt.Errorf("encode image upload: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return "", fmt.Errorf("encode image data: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("finish image upload: %w", err)
	}

	endpoint := strings.TrimRight(u.Endpoint, "/")
	if endpoint == "" {
		endpoint = "https://api.cloudinary.com"
	}
	uploadURL := endpoint + "/v1_1/" + url.PathEscape(strings.TrimSpace(u.CloudName)) + "/image/upload"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, &body)
	if err != nil {
		return "", fmt.Errorf("create Cloudinary request: %w", err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.SetBasicAuth(u.APIKey, u.APISecret)

	client := u.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("%w: Cloudinary request failed", ErrUploadFailed)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("%w: Cloudinary returned HTTP %d", ErrUploadFailed, response.StatusCode)
	}
	var result struct {
		SecureURL string `json:"secure_url"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return "", fmt.Errorf("%w: invalid Cloudinary response", ErrUploadFailed)
	}
	if !strings.HasPrefix(result.SecureURL, "https://") {
		return "", fmt.Errorf("%w: response did not contain a secure URL", ErrUploadFailed)
	}
	return result.SecureURL, nil
}

// UploadMultipart stores every file from an already parsed request, retaining
// form field names so handlers can map source-compatible fields to SQL values.
func UploadMultipart(
	ctx context.Context,
	files map[string][]*multipart.FileHeader,
	uploader MediaUploader,
) (map[string][]string, error) {
	if len(files) == 0 {
		return map[string][]string{}, nil
	}
	if uploader == nil {
		return nil, ErrNotConfigured
	}
	count := 0
	for _, fieldFiles := range files {
		count += len(fieldFiles)
	}
	if count > maxUploadCount {
		return nil, fmt.Errorf("%w: too many image files", ErrInvalidImage)
	}

	uploaded := make(map[string][]string, len(files))
	for field, fieldFiles := range files {
		for _, header := range fieldFiles {
			if header.Size > MaxImageBytes || !supportedImage(header.Filename) {
				return nil, ErrInvalidImage
			}
			file, err := header.Open()
			if err != nil {
				return nil, fmt.Errorf("open multipart image %q: %w", field, err)
			}
			contentType := header.Header.Get("Content-Type")
			secureURL, uploadErr := uploader.Upload(ctx, header.Filename, contentType, file)
			closeErr := file.Close()
			if uploadErr != nil {
				return nil, uploadErr
			}
			if closeErr != nil {
				return nil, fmt.Errorf("close multipart image %q: %w", field, closeErr)
			}
			uploaded[field] = append(uploaded[field], secureURL)
		}
	}
	return uploaded, nil
}

func supportedImage(filename string) bool {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	default:
		return false
	}
}

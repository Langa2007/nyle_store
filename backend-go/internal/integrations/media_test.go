package integrations

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudinaryUploaderPostsImageWithServerCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1_1/demo-cloud/image/upload" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "demo-key" || password != "test-secret" {
			t.Errorf("Basic auth = %q / %q / %t", username, password, ok)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("ParseMultipartForm() error = %v", err)
			return
		}
		if got := r.FormValue("folder"); got != cloudinaryFolder {
			t.Errorf("folder = %q, want %q", got, cloudinaryFolder)
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile() error = %v", err)
			return
		}
		defer file.Close()
		if header.Filename != "item.png" {
			t.Errorf("filename = %q, want item.png", header.Filename)
		}
		content, err := io.ReadAll(file)
		if err != nil || string(content) != "image-bytes" {
			t.Errorf("uploaded content = %q, error = %v", content, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"secure_url":"https://res.cloudinary.test/item.png"}`)
	}))
	defer server.Close()

	uploader := CloudinaryUploader{
		CloudName: "demo-cloud",
		APIKey:    "demo-key",
		APISecret: "test-secret",
		Endpoint:  server.URL,
	}
	got, err := uploader.Upload(context.Background(), "item.png", "image/png", strings.NewReader("image-bytes"))
	if err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if got != "https://res.cloudinary.test/item.png" {
		t.Fatalf("Upload() = %q", got)
	}
}

func TestCloudinaryUploaderRejectsMissingCredentialsAndInvalidImages(t *testing.T) {
	if _, err := (CloudinaryUploader{}).Upload(context.Background(), "image.jpg", "", strings.NewReader("data")); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("missing configuration error = %v, want ErrNotConfigured", err)
	}
	uploader := CloudinaryUploader{CloudName: "cloud", APIKey: "key", APISecret: "secret"}
	for _, testCase := range []struct {
		name string
		file string
		data string
	}{
		{name: "unsupported extension", file: "script.svg", data: "data"},
		{name: "empty image", file: "empty.jpg"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := uploader.Upload(context.Background(), testCase.file, "", strings.NewReader(testCase.data))
			if !errors.Is(err, ErrInvalidImage) {
				t.Fatalf("Upload() error = %v, want ErrInvalidImage", err)
			}
		})
	}
}

func TestCloudinaryUploaderRejectsProviderFailureAndInsecureURL(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "provider error", status: http.StatusUnauthorized, body: `{}`},
		{name: "insecure delivery URL", status: http.StatusOK, body: `{"secure_url":"http://cloudinary.test/image.jpg"}`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(testCase.status)
				_, _ = io.WriteString(w, testCase.body)
			}))
			defer server.Close()
			uploader := CloudinaryUploader{
				CloudName: "cloud", APIKey: "key", APISecret: "secret", Endpoint: server.URL,
			}
			if _, err := uploader.Upload(context.Background(), "image.jpg", "image/jpeg", strings.NewReader("image")); err == nil {
				t.Fatal("Upload() unexpectedly succeeded")
			}
		})
	}
}

type capturedUploader struct {
	calls []string
}

func (u *capturedUploader) Upload(_ context.Context, filename, _ string, source io.Reader) (string, error) {
	content, _ := io.ReadAll(source)
	u.calls = append(u.calls, filename+":"+string(content))
	return "https://res.cloudinary.test/" + filename, nil
}

func TestUploadMultipartPreservesFieldsAndRejectsUnsupportedFiles(t *testing.T) {
	var requestBody strings.Builder
	writer := multipart.NewWriter(&requestBody)
	part, err := writer.CreateFormFile("gallery_images", "gallery.webp")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, "webp-bytes")
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(requestBody.String()))
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	uploader := &capturedUploader{}
	uploaded, err := UploadMultipart(request.Context(), request.MultipartForm.File, uploader)
	if err != nil {
		t.Fatalf("UploadMultipart() error = %v", err)
	}
	if got := strings.Join(uploaded["gallery_images"], ","); got != "https://res.cloudinary.test/gallery.webp" {
		t.Fatalf("uploaded URLs = %q", got)
	}
	if len(uploader.calls) != 1 || uploader.calls[0] != "gallery.webp:webp-bytes" {
		t.Fatalf("uploader calls = %#v", uploader.calls)
	}

	badHeader := &multipart.FileHeader{Filename: "payload.svg"}
	if _, err := UploadMultipart(context.Background(), map[string][]*multipart.FileHeader{"image": {badHeader}}, uploader); !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("unsupported file error = %v, want ErrInvalidImage", err)
	}
}

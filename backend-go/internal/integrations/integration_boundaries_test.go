package integrations

import (
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

func TestMultipartCloudinaryUploadIntegration(t *testing.T) {
	var providerCalls int
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls++
		if r.Method != http.MethodPost || r.URL.Path != "/v1_1/test-cloud/image/upload" {
			t.Errorf("provider request = %s %s", r.Method, r.URL.Path)
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "test-key" || password != "test-secret" {
			t.Errorf("provider credentials = %q / %q / %t", username, password, ok)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse provider multipart form: %v", err)
			return
		}
		if got := r.FormValue("folder"); got != cloudinaryFolder {
			t.Errorf("provider folder = %q, want %q", got, cloudinaryFolder)
		}
		image, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("read provider file: %v", err)
			return
		}
		defer image.Close()
		content, err := io.ReadAll(image)
		if err != nil || header.Filename != "item.png" || string(content) != "image-bytes" {
			t.Errorf("provider file = %q, %q, error=%v", header.Filename, content, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"secure_url":"https://res.cloudinary.test/item.png"}`)
	}))
	defer provider.Close()

	var requestBody strings.Builder
	writer := multipart.NewWriter(&requestBody)
	file, err := writer.CreateFormFile("image", "item.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, "image-bytes"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader(requestBody.String()))
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatalf("parse incoming multipart form: %v", err)
	}

	uploader := CloudinaryUploader{
		CloudName: "test-cloud",
		APIKey:    "test-key",
		APISecret: "test-secret",
		Endpoint:  provider.URL,
	}
	urls, err := UploadMultipart(context.Background(), request.MultipartForm.File, uploader)
	if err != nil {
		t.Fatalf("upload multipart image: %v", err)
	}
	if providerCalls != 1 {
		t.Fatalf("provider calls = %d, want 1", providerCalls)
	}
	if got := strings.Join(urls["image"], ","); got != "https://res.cloudinary.test/item.png" {
		t.Fatalf("uploaded image URLs = %q", got)
	}
}

func TestQueueAdminRequiresAuthorizationOnEveryMountedRoute(t *testing.T) {
	redisURL := startQueueTestRedis(t)
	service, err := NewEmailQueueService(redisURL, &queueEmailSender{}, "mail@example.test")
	if err != nil {
		t.Fatalf("create email queue: %v", err)
	}
	service.SetAdminAuthorization(queueTestAdminAuth)
	t.Cleanup(func() {
		if err := service.Close(); err != nil {
			t.Errorf("close email queue: %v", err)
		}
	})
	server := httptest.NewServer(platform.NewHandler(config.Config{}, service))
	defer server.Close()

	routes := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/admin/queues"},
		{method: http.MethodGet, path: "/admin/queues/"},
		{method: http.MethodGet, path: "/admin/queues/api/queues"},
		{method: http.MethodPut, path: "/admin/queues/api/queues/emailQueue/pause"},
		{method: http.MethodPut, path: "/admin/queues/api/queues/emailQueue/resume"},
		{method: http.MethodPut, path: "/admin/queues/api/queues/emailQueue/jobs/missing/retry"},
		{method: http.MethodDelete, path: "/admin/queues/api/queues/emailQueue/jobs/missing"},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			request, err := http.NewRequest(route.method, server.URL+route.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatalf("request queue route: %v", err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusUnauthorized {
				t.Fatalf("unauthorized status = %d, want %d", response.StatusCode, http.StatusUnauthorized)
			}
			if strings.Contains(response.Header.Get("Content-Type"), "application/json") {
				var body map[string]string
				if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
					t.Fatalf("decode unauthorized response: %v", err)
				}
				if body["error"] == "" {
					t.Fatal("unauthorized response omitted an error")
				}
			}
		})
	}
}

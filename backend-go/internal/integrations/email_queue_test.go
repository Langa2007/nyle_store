package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	bullmq "github.com/taskforcesh/bullmq-go"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

type queueEmailSender struct {
	calls     atomic.Int32
	failAll   atomic.Bool
	failFirst bool
	delivered chan auth.Email
}

func (s *queueEmailSender) Send(_ context.Context, email auth.Email) error {
	call := s.calls.Add(1)
	if s.failAll.Load() {
		return errors.New("temporary provider failure")
	}
	if s.failFirst && call == 1 {
		return errors.New("temporary provider failure")
	}
	if s.delivered != nil {
		select {
		case s.delivered <- email:
		default:
		}
	}
	return nil
}

func TestEmailProcessorDecodesBullMQPayloadAndUsesConfiguredFrom(t *testing.T) {
	sender := &queueEmailSender{delivered: make(chan auth.Email, 1)}
	job := &bullmq.Job{Data: []byte(`{"to":"buyer@example.test","subject":"Hello","html":"<p>Welcome</p>"}`)}

	result, err := emailProcessor(sender, "Nyle Store <mail@example.test>")(context.Background(), job)
	if err != nil {
		t.Fatalf("process email job: %v", err)
	}
	if result == nil {
		t.Fatal("expected processor result")
	}
	select {
	case got := <-sender.delivered:
		if got.From != "Nyle Store <mail@example.test>" || got.To != "buyer@example.test" || got.Subject != "Hello" {
			t.Fatalf("unexpected delivered email: %#v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("provider was not called")
	}
}

func TestEmailProcessorRejectsMalformedPayloadWithoutProviderCall(t *testing.T) {
	sender := &queueEmailSender{}
	job := &bullmq.Job{Data: []byte(`{"to":"","subject":"missing recipient","html":"body"}`)}

	_, err := emailProcessor(sender, "sender@example.test")(context.Background(), job)
	if err == nil {
		t.Fatal("expected invalid payload to fail")
	}
	if sender.calls.Load() != 0 {
		t.Fatalf("provider called %d times for invalid payload", sender.calls.Load())
	}
}

func TestEmailQueueRedisRoundTripAndProtectedAdminRoutes(t *testing.T) {
	redisURL := startQueueTestRedis(t)
	sender := &queueEmailSender{
		failFirst: true,
		delivered: make(chan auth.Email, 1),
	}
	service, err := NewEmailQueueService(redisURL, sender, "Nyle Store <mail@example.test>")
	if err != nil {
		t.Fatalf("create email queue: %v", err)
	}
	service.SetAdminAuthorization(queueTestAdminAuth)
	t.Cleanup(func() {
		if err := service.Close(); err != nil {
			t.Errorf("close email queue: %v", err)
		}
	})

	if err := service.Send(context.Background(), auth.Email{
		To:      "buyer@example.test",
		Subject: "Queue test",
		HTML:    "<p>queued</p>",
	}); err != nil {
		t.Fatalf("enqueue email: %v", err)
	}
	counts, err := service.queue.JobCounts(context.Background(), bullmq.StateWaiting)
	if err != nil {
		t.Fatalf("read waiting count: %v", err)
	}
	if counts[bullmq.StateWaiting] != 1 {
		t.Fatalf("waiting jobs = %d, want 1", counts[bullmq.StateWaiting])
	}
	if exists, err := service.redis.Exists(context.Background(), "bull:emailQueue:meta").Result(); err != nil || exists != 1 {
		t.Fatalf("BullMQ metadata key exists=%d err=%v", exists, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	service.Start(ctx)
	t.Cleanup(cancel)
	select {
	case delivered := <-sender.delivered:
		if delivered.From != "Nyle Store <mail@example.test>" || delivered.To != "buyer@example.test" {
			t.Fatalf("unexpected delivery: %#v", delivered)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("email job was not delivered after retry")
	}
	if got := sender.calls.Load(); got != 2 {
		t.Fatalf("provider attempts = %d, want 2", got)
	}

	if verifyNodeBullMQProducer(t, redisURL) {
		select {
		case delivered := <-sender.delivered:
			if delivered.From != "Nyle Store <mail@example.test>" ||
				delivered.To != "legacy-buyer@example.test" ||
				delivered.Subject != "Node BullMQ compatibility" {
				t.Fatalf("unexpected Node BullMQ email delivery: %#v", delivered)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Go worker did not process the Node BullMQ job")
		}
		t.Log("Go worker consumed a job produced by the mounted Node BullMQ package")
	}

	server := httptest.NewServer(platform.NewHandler(config.Config{}, service))
	defer server.Close()

	sender.failAll.Store(true)
	failedJob, err := service.queue.Add(context.Background(), "sendEmail", emailJob{
		To:      "retry-buyer@example.test",
		Subject: "Admin retry",
		HTML:    "<p>retry me</p>",
	}, nil)
	if err != nil {
		t.Fatalf("enqueue job for admin retry: %v", err)
	}
	waitForQueueCount(t, service.queue, bullmq.StateFailed, 1, 8*time.Second)
	sender.failAll.Store(false)
	retryPath := "/admin/queues/api/queues/emailQueue/jobs/" + failedJob.ID + "/retry"
	if status, err := queueAdminRequest(server.URL, http.MethodPut, retryPath); err != nil || status != http.StatusOK {
		t.Fatalf("retry job request status=%d err=%v", status, err)
	}
	select {
	case delivered := <-sender.delivered:
		if delivered.To != "retry-buyer@example.test" {
			t.Fatalf("retried job delivered to %q", delivered.To)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("retried queue job was not delivered")
	}

	response, err := http.Get(server.URL + "/admin/queues")
	if err != nil {
		t.Fatalf("request queue dashboard without authorization: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized dashboard status = %d, want 401", response.StatusCode)
	}

	request, err := http.NewRequest(http.MethodGet, server.URL+"/admin/queues", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Test-Admin", "allowed")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("request queue dashboard: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK ||
		!strings.Contains(response.Header.Get("Content-Type"), "text/html") ||
		!strings.Contains(string(body), "Email queue") {
		t.Fatalf("dashboard response status=%d type=%q body missing title", response.StatusCode, response.Header.Get("Content-Type"))
	}

	aliasRequest, err := http.NewRequest(http.MethodGet, server.URL+"/admin/queues/", nil)
	if err != nil {
		t.Fatal(err)
	}
	aliasRequest.Header.Set("X-Test-Admin", "allowed")
	response, err = http.DefaultClient.Do(aliasRequest)
	if err != nil {
		t.Fatalf("request queue dashboard trailing-slash alias: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("dashboard trailing-slash status=%d, want 200", response.StatusCode)
	}

	overviewRequest, err := http.NewRequest(http.MethodGet, server.URL+"/admin/queues/api/queues", nil)
	if err != nil {
		t.Fatal(err)
	}
	overviewRequest.Header.Set("X-Test-Admin", "allowed")
	response, err = http.DefaultClient.Do(overviewRequest)
	if err != nil {
		t.Fatalf("request queue API: %v", err)
	}
	overviewBody, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("queue API status = %d, want 200", response.StatusCode)
	}
	var overview queueDashboardResponse
	if err := json.Unmarshal(overviewBody, &overview); err != nil {
		t.Fatalf("decode queue overview: %v", err)
	}
	if overview.Name != EmailQueueName || overview.Counts == nil {
		t.Fatalf("unexpected queue overview: %#v", overview)
	}

	if status, err := queueAdminRequest(server.URL, http.MethodPut, "/admin/queues/api/queues/emailQueue/pause"); err != nil || status != http.StatusOK {
		t.Fatalf("pause request status=%d err=%v", status, err)
	}
	paused, err := service.queue.IsPaused(context.Background())
	if err != nil || !paused {
		t.Fatalf("queue paused=%v err=%v, want true", paused, err)
	}
	if status, err := queueAdminRequest(server.URL, http.MethodPut, "/admin/queues/api/queues/emailQueue/resume"); err != nil || status != http.StatusOK {
		t.Fatalf("resume request status=%d err=%v", status, err)
	}
	if err := service.queue.Pause(context.Background()); err != nil {
		t.Fatalf("pause queue before remove test: %v", err)
	}
	waitingJob, err := service.queue.Add(context.Background(), "sendEmail", emailJob{
		To:      "private-recipient@example.test",
		Subject: "Admin remove",
		HTML:    "<p>private-body</p>",
	}, nil)
	if err != nil {
		t.Fatalf("enqueue job for admin removal: %v", err)
	}
	overviewRequest, err = http.NewRequest(http.MethodGet, server.URL+"/admin/queues/api/queues", nil)
	if err != nil {
		t.Fatal(err)
	}
	overviewRequest.Header.Set("X-Test-Admin", "allowed")
	response, err = http.DefaultClient.Do(overviewRequest)
	if err != nil {
		t.Fatalf("request queue overview with waiting job: %v", err)
	}
	redactedBody, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK ||
		strings.Contains(string(redactedBody), "private-recipient@example.test") ||
		strings.Contains(string(redactedBody), "private-body") {
		t.Fatalf("queue overview exposed job payload: status=%d body=%s", response.StatusCode, redactedBody)
	}
	removePath := "/admin/queues/api/queues/emailQueue/jobs/" + waitingJob.ID
	if status, err := queueAdminRequest(server.URL, http.MethodDelete, removePath); err != nil || status != http.StatusNoContent {
		t.Fatalf("remove job request status=%d err=%v", status, err)
	}
	if err := service.queue.Resume(context.Background()); err != nil {
		t.Fatalf("resume queue after remove test: %v", err)
	}
}

func queueTestAdminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Admin") != "allowed" {
			writeQueueError(w, http.StatusUnauthorized, "not authorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func queueAdminRequest(baseURL, method, path string) (int, error) {
	request, err := http.NewRequest(method, baseURL+path, nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("X-Test-Admin", "allowed")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	return response.StatusCode, nil
}

func waitForQueueCount(t *testing.T, queue emailQueueStore, state bullmq.JobState, want int64, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		counts, err := queue.JobCounts(context.Background(), state)
		if err == nil && counts[state] >= want {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	counts, err := queue.JobCounts(context.Background(), state)
	t.Fatalf("queue count for %s did not reach %d: counts=%v err=%v", state, want, counts, err)
}

func verifyNodeBullMQProducer(t *testing.T, redisURL string) bool {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("Node.js is not installed; cross-language BullMQ producer check skipped")
		return false
	}
	if err := exec.Command(node, "-e", `require.resolve("bullmq")`).Run(); err != nil {
		t.Log("BullMQ Node package is not installed; cross-language check skipped")
		return false
	}
	const producer = `const { Queue } = require("bullmq");
const u = new URL(process.argv[1]);
const connection = { host: u.hostname, port: Number(u.port || 6379), db: Number(u.pathname.slice(1) || 0) };
(async () => {
  const queue = new Queue("emailQueue", { connection });
  try { await queue.add("legacyEmail", {
    to: "legacy-buyer@example.test",
    subject: "Node BullMQ compatibility",
    html: "<p>Node job consumed by Go</p>"
  }); } finally { await queue.close(); }
})().catch((error) => { console.error(error.message); process.exitCode = 1; });`
	command := exec.Command(node, "-e", producer, redisURL)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Node BullMQ producer failed: %v: %s", err, strings.TrimSpace(string(output)))
	}
	return true
}

func startQueueTestRedis(t *testing.T) string {
	t.Helper()
	binary, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server is not installed")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve Redis test port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatalf("release Redis test port: %v", err)
	}

	command := exec.Command(binary,
		"--bind", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"--save", "",
		"--appendonly", "no",
		"--protected-mode", "yes",
	)
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if err := command.Start(); err != nil {
		t.Skipf("start redis-server: %v", err)
	}
	t.Cleanup(func() {
		_ = command.Process.Signal(os.Interrupt)
		done := make(chan error, 1)
		go func() { done <- command.Wait() }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = command.Process.Kill()
			<-done
		}
	})

	client := redis.NewClient(&redis.Options{Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))})
	t.Cleanup(func() { _ = client.Close() })
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := client.Ping(context.Background()).Err(); err == nil {
			return "redis://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + "/0"
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("redis-server did not become ready")
	return ""
}

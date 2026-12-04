package integrations

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	bullmq "github.com/taskforcesh/bullmq-go"
	"github.com/taskforcesh/bullmq-go/redisbackend"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

const EmailQueueName = "emailQueue"

type emailJob struct {
	From    string `json:"from,omitempty"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	HTML    string `json:"html"`
	Text    string `json:"text,omitempty"`
}

type emailQueueStore interface {
	Add(context.Context, string, any, *bullmq.JobOptions) (*bullmq.Job, error)
	JobCounts(context.Context, ...bullmq.JobState) (bullmq.JobCounts, error)
	Jobs(context.Context, int64, int64, bool, ...bullmq.JobState) ([]*bullmq.Job, error)
	Job(context.Context, string) (*bullmq.Job, error)
	Close() error
	IsPaused(context.Context) (bool, error)
	Pause(context.Context) error
	Resume(context.Context) error
	Remove(context.Context, string, bool) (bool, error)
	Workers(context.Context) ([]bullmq.WorkerInfo, error)
}

// EmailQueueService implements auth.EmailSender by persisting jobs in the
// BullMQ-compatible "emailQueue" Redis queue. Its worker delivers queued jobs
// through the same provider adapter used by non-queued email integrations.
type EmailQueueService struct {
	queue      emailQueueStore
	worker     *bullmq.Worker
	redis      *redis.Client
	adminAuth  func(http.Handler) http.Handler
	startOnce  sync.Once
	closeOnce  sync.Once
	closeError error
}

// NewEmailQueueService creates the queue producer, worker, and queue
// administration registrar. RedisURL is parsed by go-redis, including Redis
// TLS URLs, usernames, passwords, and database numbers. The client is pinged
// before the service is returned so a broken queue configuration is explicit.
func NewEmailQueueService(
	redisURL string,
	sender auth.EmailSender,
	defaultFrom string,
) (*EmailQueueService, error) {
	if sender == nil {
		return nil, errors.New("email provider is required")
	}
	redisOptions, err := redis.ParseURL(strings.TrimSpace(redisURL))
	if err != nil {
		return nil, fmt.Errorf("invalid Redis URL for email queue")
	}
	redisOptions.ContextTimeoutEnabled = true
	redisClient := redis.NewClient(redisOptions)

	pingCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := redisClient.Ping(pingCtx).Err(); err != nil {
		_ = redisClient.Close()
		return nil, errors.New("connect to Redis email queue: ping failed")
	}

	backend := redisbackend.New(redisbackend.Options{
		Client: redisClient,
		Prefix: "bull",
	})
	attempts := int64(3)
	queue, err := bullmq.NewQueue(EmailQueueName, &bullmq.QueueOptions{
		Backend: backend,
		DefaultJobOptions: &bullmq.JobOptions{
			Attempts:         &attempts,
			Backoff:          &bullmq.Backoff{Type: bullmq.BackoffExponential, Delay: 1000},
			RemoveOnComplete: bullmq.RemoveAll(),
			// Failed email payloads can contain time-limited links or codes.
			// Retain them only briefly for operational diagnosis.
			RemoveOnFail: bullmq.KeepAge(15 * 60),
		},
	})
	if err != nil {
		_ = redisClient.Close()
		return nil, fmt.Errorf("initialize BullMQ email queue: %w", err)
	}

	worker, err := bullmq.NewWorker(EmailQueueName, emailProcessor(sender, defaultFrom), &bullmq.WorkerOptions{
		Backend:     backend,
		Name:        "nyle-go-email-worker",
		Concurrency: 2,
		OnError: func(err error) {
			// Do not log job payloads or Redis connection URLs.
			log.Printf("email queue worker error: %v", err)
		},
	})
	if err != nil {
		_ = queue.Close()
		_ = redisClient.Close()
		return nil, fmt.Errorf("initialize BullMQ email worker: %w", err)
	}

	return &EmailQueueService{
		queue:  queue,
		worker: worker,
		redis:  redisClient,
	}, nil
}

// SetAdminAuthorization attaches the existing application administrator
// verifier to every queue UI and management route.
func (s *EmailQueueService) SetAdminAuthorization(middleware func(http.Handler) http.Handler) {
	if s != nil {
		s.adminAuth = middleware
	}
}

// Send enqueues an email and returns after Redis accepts the job. The worker
// applies retry/backoff policy and hands the message to the configured email
// provider.
func (s *EmailQueueService) Send(ctx context.Context, email auth.Email) error {
	if s == nil || s.queue == nil {
		return errors.New("email queue is unavailable")
	}
	job := emailJob{
		From:    strings.TrimSpace(email.From),
		To:      strings.TrimSpace(email.To),
		Subject: email.Subject,
		HTML:    email.HTML,
		Text:    email.Text,
	}
	if job.To == "" || strings.TrimSpace(job.Subject) == "" || (job.HTML == "" && job.Text == "") {
		return errors.New("email queue job is invalid")
	}
	if _, err := s.queue.Add(ctx, "sendEmail", job, nil); err != nil {
		return fmt.Errorf("enqueue email job: %w", err)
	}
	return nil
}

// Start runs the worker until ctx is cancelled. It is safe to call more than
// once; the BullMQ worker itself has a single Run lifecycle.
func (s *EmailQueueService) Start(ctx context.Context) {
	if s == nil || s.worker == nil {
		return
	}
	s.startOnce.Do(func() {
		go func() {
			err := s.worker.Run(ctx)
			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("email queue worker stopped: %v", err)
			}
		}()
	})
}

// Close gracefully stops the worker and releases the Redis client.
func (s *EmailQueueService) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		if s.worker != nil {
			s.closeError = s.worker.Close()
		}
		if s.queue != nil {
			if err := s.queue.Close(); err != nil && s.closeError == nil {
				s.closeError = err
			}
		}
		if s.redis != nil {
			if err := s.redis.Close(); err != nil && s.closeError == nil {
				s.closeError = err
			}
		}
	})
	return s.closeError
}

func emailProcessor(sender auth.EmailSender, defaultFrom string) bullmq.Processor {
	return func(ctx context.Context, job *bullmq.Job) (any, error) {
		if job == nil {
			return nil, bullmq.NewUnrecoverableError("email job is missing")
		}
		var payload emailJob
		if err := job.DecodeData(&payload); err != nil {
			return nil, bullmq.NewUnrecoverableError("invalid email job payload")
		}
		payload.To = strings.TrimSpace(payload.To)
		payload.Subject = strings.TrimSpace(payload.Subject)
		if payload.To == "" || payload.Subject == "" || (payload.HTML == "" && payload.Text == "") {
			return nil, bullmq.NewUnrecoverableError("email job is missing required fields")
		}
		if strings.TrimSpace(payload.From) == "" {
			payload.From = defaultFrom
		}
		if err := sender.Send(ctx, auth.Email{
			From:    payload.From,
			To:      payload.To,
			Subject: payload.Subject,
			HTML:    payload.HTML,
			Text:    payload.Text,
		}); err != nil {
			return nil, err
		}
		return map[string]bool{"sent": true}, nil
	}
}

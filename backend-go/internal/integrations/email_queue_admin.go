package integrations

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strings"

	bullmq "github.com/taskforcesh/bullmq-go"
)

var emailQueueStates = []bullmq.JobState{
	bullmq.StateWaiting,
	bullmq.StateActive,
	bullmq.StateDelayed,
	bullmq.StatePrioritized,
	bullmq.StateCompleted,
	bullmq.StateFailed,
	bullmq.StateWaitingChildren,
}

type queueJobSummary struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	State        bullmq.JobState `json:"state"`
	AttemptsMade int64           `json:"attemptsMade"`
	Timestamp    int64           `json:"timestamp"`
	FailedReason string          `json:"failedReason,omitempty"`
}

type queueDashboardResponse struct {
	Name        string            `json:"name"`
	Paused      bool              `json:"paused"`
	WorkerCount int               `json:"workerCount"`
	Counts      bullmq.JobCounts  `json:"counts"`
	Jobs        []queueJobSummary `json:"jobs"`
}

func (s *EmailQueueService) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /admin/queues", s.protect(http.HandlerFunc(s.dashboard)))
	mux.Handle("GET /admin/queues/{$}", s.protect(http.HandlerFunc(s.dashboard)))
	mux.Handle("GET /admin/queues/api/queues", s.protect(http.HandlerFunc(s.queueOverview)))
	mux.Handle("PUT /admin/queues/api/queues/"+EmailQueueName+"/pause", s.protect(http.HandlerFunc(s.pauseQueue)))
	mux.Handle("PUT /admin/queues/api/queues/"+EmailQueueName+"/resume", s.protect(http.HandlerFunc(s.resumeQueue)))
	mux.Handle("PUT /admin/queues/api/queues/"+EmailQueueName+"/jobs/{jobID}/retry", s.protect(http.HandlerFunc(s.retryJob)))
	mux.Handle("DELETE /admin/queues/api/queues/"+EmailQueueName+"/jobs/{jobID}", s.protect(http.HandlerFunc(s.removeJob)))
}

func (s *EmailQueueService) protect(next http.Handler) http.Handler {
	if s.adminAuth == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeQueueError(w, http.StatusUnauthorized, "administrator authorization is required")
		})
	}
	return s.adminAuth(next)
}

func (s *EmailQueueService) dashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(emailQueueDashboardHTML))
}

func (s *EmailQueueService) queueOverview(w http.ResponseWriter, r *http.Request) {
	if s.queue == nil {
		writeQueueError(w, http.StatusServiceUnavailable, "email queue is unavailable")
		return
	}
	ctx := r.Context()
	counts, err := s.queue.JobCounts(ctx, emailQueueStates...)
	if err != nil {
		s.queueFailure(w, "read job counts", err)
		return
	}
	paused, err := s.queue.IsPaused(ctx)
	if err != nil {
		s.queueFailure(w, "read queue state", err)
		return
	}
	workers, err := s.queue.Workers(ctx)
	if err != nil {
		s.queueFailure(w, "read queue workers", err)
		return
	}

	summaries := make([]queueJobSummary, 0, 25)
	for _, state := range emailQueueStates {
		count := counts[state]
		if count < 1 {
			continue
		}
		limit := min(count, 20)
		jobs, err := s.queue.Jobs(ctx, 0, limit-1, state != bullmq.StateCompleted && state != bullmq.StateFailed, state)
		if err != nil {
			s.queueFailure(w, "read queued jobs", err)
			return
		}
		for _, job := range jobs {
			reason := strings.TrimSpace(job.FailedReason)
			if len(reason) > 240 {
				reason = reason[:240]
			}
			summaries = append(summaries, queueJobSummary{
				ID:           job.ID,
				Name:         job.Name,
				State:        state,
				AttemptsMade: job.AttemptsMade,
				Timestamp:    job.Timestamp,
				FailedReason: reason,
			})
		}
	}
	sort.SliceStable(summaries, func(i, j int) bool {
		return summaries[i].Timestamp > summaries[j].Timestamp
	})
	if len(summaries) > 25 {
		summaries = summaries[:25]
	}

	writeQueueJSON(w, http.StatusOK, queueDashboardResponse{
		Name:        EmailQueueName,
		Paused:      paused,
		WorkerCount: len(workers),
		Counts:      counts,
		Jobs:        summaries,
	})
}

func (s *EmailQueueService) pauseQueue(w http.ResponseWriter, r *http.Request) {
	if s.queue == nil {
		writeQueueError(w, http.StatusServiceUnavailable, "email queue is unavailable")
		return
	}
	if err := s.queue.Pause(r.Context()); err != nil {
		s.queueFailure(w, "pause queue", err)
		return
	}
	writeQueueJSON(w, http.StatusOK, map[string]bool{"paused": true})
}

func (s *EmailQueueService) resumeQueue(w http.ResponseWriter, r *http.Request) {
	if s.queue == nil {
		writeQueueError(w, http.StatusServiceUnavailable, "email queue is unavailable")
		return
	}
	if err := s.queue.Resume(r.Context()); err != nil {
		s.queueFailure(w, "resume queue", err)
		return
	}
	writeQueueJSON(w, http.StatusOK, map[string]bool{"paused": false})
}

func (s *EmailQueueService) retryJob(w http.ResponseWriter, r *http.Request) {
	if s.queue == nil {
		writeQueueError(w, http.StatusServiceUnavailable, "email queue is unavailable")
		return
	}
	jobID := strings.TrimSpace(r.PathValue("jobID"))
	if jobID == "" {
		writeQueueError(w, http.StatusBadRequest, "job id is required")
		return
	}
	job, err := s.queue.Job(r.Context(), jobID)
	if err != nil {
		s.queueFailure(w, "read job for retry", err)
		return
	}
	if job == nil {
		writeQueueError(w, http.StatusNotFound, "job not found")
		return
	}
	state, err := job.State(r.Context())
	if err != nil {
		s.queueFailure(w, "read job state", err)
		return
	}
	if state != bullmq.StateFailed && state != bullmq.StateCompleted {
		writeQueueError(w, http.StatusConflict, "only completed or failed jobs can be retried")
		return
	}
	if err := job.Retry(r.Context(), state, nil); err != nil {
		s.queueFailure(w, "retry job", err)
		return
	}
	writeQueueJSON(w, http.StatusOK, map[string]string{"id": jobID, "state": string(bullmq.StateWaiting)})
}

func (s *EmailQueueService) removeJob(w http.ResponseWriter, r *http.Request) {
	if s.queue == nil {
		writeQueueError(w, http.StatusServiceUnavailable, "email queue is unavailable")
		return
	}
	jobID := strings.TrimSpace(r.PathValue("jobID"))
	if jobID == "" {
		writeQueueError(w, http.StatusBadRequest, "job id is required")
		return
	}
	removed, err := s.queue.Remove(r.Context(), jobID, false)
	if err != nil {
		s.queueFailure(w, "remove job", err)
		return
	}
	if !removed {
		writeQueueError(w, http.StatusConflict, "job not found or is currently locked")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *EmailQueueService) queueFailure(w http.ResponseWriter, operation string, err error) {
	if err == nil {
		err = errors.New("unknown queue error")
	}
	log.Printf("email queue administration could not %s: %v", operation, err)
	writeQueueError(w, http.StatusServiceUnavailable, "email queue operation failed")
}

func writeQueueJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("encode email queue response: %v", err)
	}
}

func writeQueueError(w http.ResponseWriter, status int, message string) {
	writeQueueJSON(w, status, map[string]string{"error": message})
}

const emailQueueDashboardHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Nyle email queue</title>
<style>
body{font:15px system-ui,sans-serif;margin:2rem auto;max-width:1100px;padding:0 1rem;color:#17212b;background:#f6f8fa}
header,.panel{background:#fff;border:1px solid #d8dee4;border-radius:8px;padding:1rem;margin:1rem 0}
header{display:flex;justify-content:space-between;align-items:center;gap:1rem}
h1{font-size:1.4rem;margin:0}button{padding:.45rem .7rem;border:1px solid #8c959f;border-radius:5px;background:#fff;cursor:pointer}
button:focus-visible{outline:3px solid #0969da}button[disabled]{opacity:.5;cursor:wait}
.counts{display:grid;grid-template-columns:repeat(auto-fit,minmax(120px,1fr));gap:.5rem}
.count{padding:.8rem;background:#f6f8fa;border-radius:6px}.count strong{display:block;font-size:1.25rem}
.table-wrap{overflow:auto}table{width:100%;border-collapse:collapse;background:#fff}th,td{text-align:left;padding:.6rem;border-bottom:1px solid #d8dee4;vertical-align:top}
td.reason{max-width:360px;overflow-wrap:anywhere}#notice{min-height:1.5rem;color:#8a2c0d}
</style>
</head>
<body>
<header><div><h1>Email queue</h1><p>Redis/BullMQ queue: <code>emailQueue</code></p></div>
<div><button id="refresh">Refresh</button> <button id="toggle">Pause queue</button></div></header>
<p id="notice" role="status" aria-live="polite"></p>
<section class="panel"><h2>Job counts</h2><div id="counts" class="counts"></div></section>
<section class="panel"><h2>Recent jobs</h2><div class="table-wrap"><table><thead><tr><th>ID</th><th>Name</th><th>State</th><th>Attempts</th><th>Created</th><th>Failure</th><th>Actions</th></tr></thead><tbody id="jobs"></tbody></table></div></section>
<script>
const api="/admin/queues/api/queues", states=["waiting","active","delayed","prioritized","completed","failed","waiting-children"];
const el=(id)=>document.getElementById(id);
function cell(row,text,cls){const node=document.createElement("td");node.textContent=text||"—";if(cls)node.className=cls;row.appendChild(node);return node;}
async function request(path,method="GET"){const response=await fetch(path,{method,credentials:"same-origin",headers:{"Accept":"application/json"}});if(!response.ok)throw new Error("Queue request failed ("+response.status+")");return response.status===204?null:response.json();}
async function refresh(){el("notice").textContent="";try{const data=await request(api);el("counts").replaceChildren();for(const state of states){const item=document.createElement("div");item.className="count";const value=document.createElement("strong");value.textContent=String(data.counts[state]||0);item.append(value,document.createTextNode(state));el("counts").appendChild(item);}el("toggle").textContent=data.paused?"Resume queue":"Pause queue";el("jobs").replaceChildren();for(const job of data.jobs||[]){const row=document.createElement("tr");cell(row,job.id);cell(row,job.name);cell(row,job.state);cell(row,String(job.attemptsMade));cell(row,job.timestamp?new Date(job.timestamp).toLocaleString():"—");cell(row,job.failedReason,"reason");const actions=cell(row,"");if(job.state==="failed"||job.state==="completed"){const retry=document.createElement("button");retry.textContent="Retry";retry.addEventListener("click",()=>act("/emailQueue/jobs/"+encodeURIComponent(job.id)+"/retry","PUT"));actions.append(retry,document.createTextNode(" "));}if(job.state!=="active"){const remove=document.createElement("button");remove.textContent="Remove";remove.addEventListener("click",()=>act("/emailQueue/jobs/"+encodeURIComponent(job.id),"DELETE"));actions.appendChild(remove);}el("jobs").appendChild(row);}}catch(error){el("notice").textContent=error.message;}}
async function act(path,method){try{await request(api+path,method);await refresh();}catch(error){el("notice").textContent=error.message;}}
el("refresh").addEventListener("click",refresh);el("toggle").addEventListener("click",async()=>{try{const data=await request(api+"/emailQueue/"+(el("toggle").textContent.startsWith("Pause")?"pause":"resume"),"PUT");await refresh();el("notice").textContent=data.paused?"Queue paused":"Queue resumed";}catch(error){el("notice").textContent=error.message;}});refresh();setInterval(refresh,10000);
</script>
</body>
</html>`

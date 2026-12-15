package report

import (
	"context"
	"testing"
)

type workerTestRepository struct {
	job       AIJob
	failed    AIJob
	completed bool
}

func (r *workerTestRepository) ClaimAIJob(context.Context) (AIJob, bool, error) {
	return r.job, true, nil
}
func (r *workerTestRepository) CompleteAIJob(context.Context, string, string) error {
	r.completed = true
	return nil
}
func (r *workerTestRepository) RetryOrFailAIJob(_ context.Context, job AIJob) error {
	r.failed = job
	return nil
}

func TestWorkerDoesNotGenerateOldModelJobsWithNewProvider(t *testing.T) {
	repository := &workerTestRepository{job: AIJob{ID: "old", Model: "openrouter/free", Attempts: 1, MaxAttempts: 3}}
	worker := NewWorker(repository, NewGroqClient("", ""))
	worked, err := worker.ProcessOne(context.Background())
	if err != nil || !worked || repository.completed || repository.failed.Attempts != 3 {
		t.Fatalf("worked=%v err=%v repository=%+v", worked, err, repository)
	}
}

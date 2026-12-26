package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	QueueInvariantCheck = "invariant_check"
	QueueBackupRun      = "backup_run"
)

type InvariantCheckArgs struct {
	JobRecordID string `json:"job_record_id"`
}

func (InvariantCheckArgs) Kind() string { return QueueInvariantCheck }

type InvariantCheckWorker struct {
	river.WorkerDefaults[InvariantCheckArgs]
	Pool *pgxpool.Pool
}

func (w *InvariantCheckWorker) Work(ctx context.Context, job *river.Job[InvariantCheckArgs]) error {
	recID := job.Args.JobRecordID
	_, _ = w.Pool.Exec(ctx, `
		UPDATE job_record SET status = 'running', attempts = $2, updated_at = now() WHERE id = $1
	`, recID, job.Attempt)

	report, err := system.RunCoreInvariants(ctx, w.Pool)
	if err != nil {
		_, _ = w.Pool.Exec(ctx, `
			UPDATE job_record SET status = 'failed', last_error = $2, updated_at = now() WHERE id = $1
		`, recID, err.Error())
		return err
	}
	if !report.OK {
		raw, _ := json.Marshal(report.Checks)
		msg := "Pelanggaran invariant terdeteksi: " + string(raw)
		_, _ = w.Pool.Exec(ctx, `
			UPDATE job_record SET status = 'failed', last_error = $2, updated_at = now() WHERE id = $1
		`, recID, msg)
		return fmt.Errorf("%s", msg)
	}
	_, _ = w.Pool.Exec(ctx, `
		UPDATE job_record SET status = 'completed', last_error = NULL, updated_at = now() WHERE id = $1
	`, recID)
	return nil
}

type BackupArgs struct {
	JobRecordID string `json:"job_record_id,omitempty"`
}

func (BackupArgs) Kind() string { return QueueBackupRun }

type BackupWorker struct {
	river.WorkerDefaults[BackupArgs]
	Pool      *pgxpool.Pool
	SystemSvc *system.Service
}

func (w *BackupWorker) Work(ctx context.Context, job *river.Job[BackupArgs]) error {
	recID := job.Args.JobRecordID
	if recID == "" {
		recID = shared.NewID("job")
		payloadBytes, _ := json.Marshal(map[string]any{"type": QueueBackupRun, "scheduled": true})
		_, _ = w.Pool.Exec(ctx, `
			INSERT INTO job_record (id, queue, river_job_id, payload, status, attempts, max_attempts)
			VALUES ($1, $2, $3, $4, 'running', $5, $6)
		`, recID, QueueBackupRun, job.ID, payloadBytes, job.Attempt, job.MaxAttempts)
	} else {
		_, _ = w.Pool.Exec(ctx, `
			UPDATE job_record SET status = 'running', attempts = $2, updated_at = now() WHERE id = $1
		`, recID, job.Attempt)
	}

	bkp, _, err := w.SystemSvc.CreateScheduledBackup(ctx)
	if err != nil {
		_, _ = w.Pool.Exec(ctx, `
			UPDATE job_record SET status = 'failed', last_error = $2, updated_at = now() WHERE id = $1
		`, recID, err.Error())
		return err
	}
	if bkp.OffsiteStatus == "failed" {
		msg := "Backup lokal berhasil tetapi salinan offsite gagal."
		if bkp.Error != nil && *bkp.Error != "" {
			msg = msg + " " + *bkp.Error
		}
		_, _ = w.Pool.Exec(ctx, `
			UPDATE job_record SET status = 'failed', last_error = $2, updated_at = now() WHERE id = $1
		`, recID, msg)
		return fmt.Errorf("%s", msg)
	}

	_, _ = w.Pool.Exec(ctx, `
		UPDATE job_record SET status = 'completed', last_error = NULL, updated_at = now() WHERE id = $1
	`, recID)
	return nil
}

type JobRecord struct {
	ID          string          `json:"id"`
	Queue       string          `json:"queue"`
	RiverJobID  *int64          `json:"riverJobId"`
	Payload     json.RawMessage `json:"payload"`
	Status      string          `json:"status"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"maxAttempts"`
	LastError   *string         `json:"lastError"`
	CreatedBy   *string         `json:"createdBy"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

type Service struct {
	pool   *pgxpool.Pool
	client *river.Client[pgx.Tx]
}

// NewService creates a River client. When workers is nil, Queues is omitted so
// insert-only API processes start cleanly without River rejecting the config (REV-A1).
func NewService(pool *pgxpool.Pool, workers *river.Workers) (*Service, error) {
	return NewServiceWithPeriodic(pool, workers, nil)
}

// NewServiceWithPeriodic creates a River client with optional periodic jobs (e.g. daily backups).
func NewServiceWithPeriodic(pool *pgxpool.Pool, workers *river.Workers, periodicJobs []*river.PeriodicJob) (*Service, error) {
	cfg := &river.Config{
		Workers:      workers,
		PeriodicJobs: periodicJobs,
	}
	if workers != nil {
		cfg.Queues = map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 5},
		}
	}
	client, err := river.NewClient(riverpgxv5.New(pool), cfg)
	if err != nil {
		return nil, err
	}
	return &Service{pool: pool, client: client}, nil
}

func (s *Service) Client() *river.Client[pgx.Tx] {
	return s.client
}

func (s *Service) ListJobs(ctx context.Context, actor *auth.Actor) ([]JobRecord, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, queue, river_job_id, payload, status, attempts, max_attempts, last_error, created_by, created_at, updated_at
		FROM job_record
		ORDER BY created_at DESC
		LIMIT 100
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar job.", err)
	}
	defer rows.Close()
	out := []JobRecord{}
	for rows.Next() {
		var j JobRecord
		if err := rows.Scan(&j.ID, &j.Queue, &j.RiverJobID, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts, &j.LastError, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

func (s *Service) EnqueueInvariantCheck(ctx context.Context, actor *auth.Actor, meta system.AuditMeta) (*JobRecord, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi job.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	recID := shared.NewID("job")
	res, err := s.client.InsertTx(ctx, tx, InvariantCheckArgs{JobRecordID: recID}, &river.InsertOpts{MaxAttempts: 3})
	if err != nil {
		return nil, shared.Internal("Gagal mengantrekan job River.", err)
	}

	payloadBytes, _ := json.Marshal(map[string]any{"type": QueueInvariantCheck})
	var j JobRecord
	err = tx.QueryRow(ctx, `
		INSERT INTO job_record (id, queue, river_job_id, payload, status, attempts, max_attempts, created_by)
		VALUES ($1, $2, $3, $4, 'queued', 0, 3, $5)
		RETURNING id, queue, river_job_id, payload, status, attempts, max_attempts, last_error, created_by, created_at, updated_at
	`, recID, QueueInvariantCheck, res.Job.ID, payloadBytes, actor.ID).Scan(
		&j.ID, &j.Queue, &j.RiverJobID, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts, &j.LastError, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan metadata job.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "job_enqueue", "job_record", &j.ID, nil, nil, j, "Antrekan cek invariant", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit job.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit job.", err)
	}
	return &j, nil
}

func (s *Service) RetryJob(ctx context.Context, actor *auth.Actor, jobRecordID string, meta system.AuditMeta) (*JobRecord, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi retry.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var queue string
	err = tx.QueryRow(ctx, `SELECT queue FROM job_record WHERE id = $1 FOR UPDATE`, jobRecordID).Scan(&queue)
	if err != nil {
		return nil, shared.NotFound("Job tidak ditemukan.")
	}
	var resID int64
	if queue == QueueBackupRun {
		res, err := s.client.InsertTx(ctx, tx, BackupArgs{JobRecordID: jobRecordID}, &river.InsertOpts{MaxAttempts: 3})
		if err != nil {
			return nil, shared.Internal("Gagal mengantrekan ulang job backup.", err)
		}
		resID = res.Job.ID
	} else {
		res, err := s.client.InsertTx(ctx, tx, InvariantCheckArgs{JobRecordID: jobRecordID}, &river.InsertOpts{MaxAttempts: 3})
		if err != nil {
			return nil, shared.Internal("Gagal mengantrekan ulang job.", err)
		}
		resID = res.Job.ID
	}
	var j JobRecord
	err = tx.QueryRow(ctx, `
		UPDATE job_record SET status = 'queued', river_job_id = $2, last_error = NULL, updated_at = now()
		WHERE id = $1
		RETURNING id, queue, river_job_id, payload, status, attempts, max_attempts, last_error, created_by, created_at, updated_at
	`, jobRecordID, resID).Scan(
		&j.ID, &j.Queue, &j.RiverJobID, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts, &j.LastError, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui job.", err)
	}
	_ = system.WriteAuditTx(ctx, tx, actor, "job_retry", "job_record", &j.ID, nil, nil, j, "Ulangi job", meta)
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit retry job.", err)
	}
	return &j, nil
}

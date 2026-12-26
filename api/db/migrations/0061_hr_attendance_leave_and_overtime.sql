-- +goose Up

CREATE TABLE IF NOT EXISTS hr_holiday (
    id text PRIMARY KEY,
    holiday_date date NOT NULL UNIQUE,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('national', 'joint_leave')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS hr_shift (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    code text NOT NULL,
    name text NOT NULL,
    start_time time NOT NULL,
    end_time time NOT NULL,
    break_minutes integer NOT NULL DEFAULT 0 CHECK (break_minutes >= 0),
    active boolean NOT NULL DEFAULT true,
    UNIQUE (branch_id, code)
);

CREATE TABLE IF NOT EXISTS hr_attendance_period (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    start_date date NOT NULL,
    end_date date NOT NULL CHECK (end_date >= start_date),
    status text NOT NULL DEFAULT 'locked' CHECK (status IN ('locked', 'open')),
    locked_by text NOT NULL,
    locked_at timestamptz NOT NULL DEFAULT now(),
    reopened_by text,
    reopened_at timestamptz,
    reopen_reason text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS hr_attendance_period_branch_idx ON hr_attendance_period(branch_id, start_date);

CREATE TABLE IF NOT EXISTS hr_attendance (
    id text PRIMARY KEY,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    work_date date NOT NULL,
    shift_id text REFERENCES hr_shift(id) ON DELETE RESTRICT,
    clock_in time,
    clock_out time,
    status text NOT NULL CHECK (status IN ('present', 'absent', 'leave', 'rest_day')),
    source text NOT NULL CHECK (source IN ('manual', 'import', 'correction')),
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (employee_id, work_date)
);

CREATE TABLE IF NOT EXISTS hr_attendance_correction (
    id text PRIMARY KEY,
    attendance_id text NOT NULL REFERENCES hr_attendance(id) ON DELETE RESTRICT,
    old_clock_in time,
    old_clock_out time,
    old_status text NOT NULL,
    new_clock_in time,
    new_clock_out time,
    new_status text NOT NULL CHECK (new_status IN ('present', 'absent', 'leave', 'rest_day')),
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    decided_by text,
    decided_at timestamptz
);

CREATE TABLE IF NOT EXISTS hr_leave_request (
    id text PRIMARY KEY,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    leave_type text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL CHECK (end_date >= start_date),
    days numeric(6,2) NOT NULL CHECK (days > 0),
    note_enc text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    decided_by text,
    decided_at timestamptz
);

CREATE INDEX IF NOT EXISTS hr_leave_request_employee_idx ON hr_leave_request(employee_id, start_date);

-- Saldo cuti = SUM(days). Append-only.
CREATE TABLE IF NOT EXISTS hr_leave_ledger (
    id text PRIMARY KEY,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    leave_type text NOT NULL,
    entry_type text NOT NULL CHECK (entry_type IN ('grant', 'use', 'reversal', 'adjust')),
    days numeric(6,2) NOT NULL CHECK (days <> 0),
    period_key text NOT NULL DEFAULT '',
    request_id text REFERENCES hr_leave_request(id) ON DELETE RESTRICT,
    reason text NOT NULL DEFAULT '',
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS hr_leave_ledger_grant_uidx ON hr_leave_ledger(employee_id, period_key) WHERE entry_type = 'grant';

CREATE UNIQUE INDEX IF NOT EXISTS hr_leave_ledger_request_uidx ON hr_leave_ledger(request_id, entry_type) WHERE request_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS hr_overtime (
    id text PRIMARY KEY,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    work_date date NOT NULL,
    hours numeric(5,2) NOT NULL CHECK (hours > 0),
    day_type text NOT NULL CHECK (day_type IN ('workday', 'holiday', 'holiday_short')),
    multiplier_units numeric(8,4) NOT NULL CHECK (multiplier_units > 0),
    instruction text NOT NULL,
    consent_at timestamptz,
    consent_by text,
    consent_method text CHECK (consent_method IN ('self', 'written')),
    consent_evidence text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    decided_by text,
    decided_at timestamptz,
    CONSTRAINT hr_overtime_consent_chk CHECK (status <> 'approved' OR consent_at IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS hr_overtime_employee_idx ON hr_overtime(employee_id, work_date);

DROP TRIGGER IF EXISTS hr_leave_ledger_append_only ON hr_leave_ledger;

CREATE TRIGGER hr_leave_ledger_append_only BEFORE UPDATE OR DELETE ON hr_leave_ledger FOR EACH ROW EXECUTE FUNCTION f7hr_append_only();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION f7hr_guard_locked_attendance() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'INSERT' AND EXISTS (SELECT 1 FROM hr_attendance_period p WHERE p.status = 'locked'
        AND p.branch_id = OLD.branch_id AND OLD.work_date BETWEEN p.start_date AND p.end_date) THEN
        RAISE EXCEPTION 'periode absensi terkunci' USING ERRCODE = '23514';
    END IF;
    IF TG_OP <> 'DELETE' AND EXISTS (SELECT 1 FROM hr_attendance_period p WHERE p.status = 'locked'
        AND p.branch_id = NEW.branch_id AND NEW.work_date BETWEEN p.start_date AND p.end_date) THEN
        RAISE EXCEPTION 'periode absensi terkunci' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS hr_attendance_locked ON hr_attendance;

CREATE TRIGGER hr_attendance_locked BEFORE INSERT OR UPDATE OR DELETE ON hr_attendance FOR EACH ROW EXECUTE FUNCTION f7hr_guard_locked_attendance();

-- +goose Down
SELECT 1;

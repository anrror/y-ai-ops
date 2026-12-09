package pgstore

import (
	"context"
	"database/sql"

	"aiops/internal/session"
)

// SessionStore 是 session.Store 的 PostgreSQL 实现。
type SessionStore struct {
	db *DB
}

var _ session.Store = (*SessionStore)(nil)

// NewSessionStore 构造 SessionStore。
func NewSessionStore(db *DB) *SessionStore { return &SessionStore{db: db} }

const (
	sessionUpsertSQL = `INSERT INTO session (id, channel, channel_ref, identity_id, status, context, created_at, last_active_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (id) DO UPDATE SET channel = EXCLUDED.channel, channel_ref = EXCLUDED.channel_ref, identity_id = EXCLUDED.identity_id, status = EXCLUDED.status, context = EXCLUDED.context, created_at = EXCLUDED.created_at, last_active_at = EXCLUDED.last_active_at`
	sessionGetSQL    = `SELECT id, channel, channel_ref, identity_id, status, context, created_at, last_active_at FROM session WHERE id = $1`
	sessionFindSQL   = `SELECT id, channel, channel_ref, identity_id, status, context, created_at, last_active_at FROM session WHERE channel = $1 AND channel_ref = $2 AND status = $3`
	sessionListSQL   = `SELECT id, channel, channel_ref, identity_id, status, context, created_at, last_active_at FROM session ORDER BY id ASC`

	taskUpsertSQL = `INSERT INTO task (id, session_id, intent, status, input, result, error_reason, created_at, started_at, finished_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT (id) DO UPDATE SET session_id = EXCLUDED.session_id, intent = EXCLUDED.intent, status = EXCLUDED.status, input = EXCLUDED.input, result = EXCLUDED.result, error_reason = EXCLUDED.error_reason, created_at = EXCLUDED.created_at, started_at = EXCLUDED.started_at, finished_at = EXCLUDED.finished_at`
	taskGetSQL    = `SELECT id, session_id, intent, status, input, result, error_reason, created_at, started_at, finished_at FROM task WHERE id = $1`
	taskListSQL   = `SELECT id, session_id, intent, status, input, result, error_reason, created_at, started_at, finished_at FROM task ORDER BY id ASC`
)

// SaveSession 幂等写入会话（新会话 INSERT，重复保存走 ON CONFLICT 覆盖）。
func (s *SessionStore) SaveSession(ctx context.Context, sess session.Session) error {
	id := sess.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return err
		}
	}
	ctxJSON, err := marshalJSON(sess.Context)
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, sessionUpsertSQL,
		id, sess.Channel, sess.ChannelRef, nullableString(sess.IdentityID), sess.Status, ctxJSON, sess.CreatedAt, sess.LastActiveAt)
	return err
}

// GetSession 按 id 读取会话；未命中返回 (Session{}, false)。
func (s *SessionStore) GetSession(ctx context.Context, id string) (session.Session, bool) {
	row := s.db.db.QueryRowContext(ctx, sessionGetSQL, id)
	var (
		sess       session.Session
		identityID sql.NullString
		ctxJSON    []byte
	)
	if err := row.Scan(&sess.ID, &sess.Channel, &sess.ChannelRef, &identityID, &sess.Status, &ctxJSON, &sess.CreatedAt, &sess.LastActiveAt); err != nil {
		return session.Session{}, false
	}
	sess.IdentityID = identityID.String
	if err := unmarshalJSON(ctxJSON, &sess.Context); err != nil {
		return session.Session{}, false
	}
	return sess, true
}

// FindActiveSession 按 channel + channel_ref + status='active' 定位活跃会话。
func (s *SessionStore) FindActiveSession(ctx context.Context, channel, channelRef string) (session.Session, bool) {
	row := s.db.db.QueryRowContext(ctx, sessionFindSQL, channel, channelRef, session.SessionActive)
	var (
		sess       session.Session
		identityID sql.NullString
		ctxJSON    []byte
	)
	if err := row.Scan(&sess.ID, &sess.Channel, &sess.ChannelRef, &identityID, &sess.Status, &ctxJSON, &sess.CreatedAt, &sess.LastActiveAt); err != nil {
		return session.Session{}, false
	}
	sess.IdentityID = identityID.String
	if err := unmarshalJSON(ctxJSON, &sess.Context); err != nil {
		return session.Session{}, false
	}
	return sess, true
}

// SaveTask 幂等写入任务。
func (s *SessionStore) SaveTask(ctx context.Context, t session.Task) error {
	id := t.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return err
		}
	}
	inputJSON, err := marshalJSON(t.Input)
	if err != nil {
		return err
	}
	resultJSON, err := marshalJSON(t.Result)
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, taskUpsertSQL,
		id, t.SessionID, t.Intent, t.Status, inputJSON, resultJSON,
		nullableText(t.ErrorReason), t.CreatedAt, nullableTime(t.StartedAt), nullableTime(t.FinishedAt))
	return err
}

// GetTask 按 id 读取任务；未命中返回 (Task{}, false)。
func (s *SessionStore) GetTask(ctx context.Context, id string) (session.Task, bool) {
	row := s.db.db.QueryRowContext(ctx, taskGetSQL, id)
	var (
		t           session.Task
		inputJSON   []byte
		resultJSON  []byte
		errorReason sql.NullString
		startedAt   sql.NullTime
		finishedAt  sql.NullTime
	)
	if err := row.Scan(&t.ID, &t.SessionID, &t.Intent, &t.Status, &inputJSON, &resultJSON, &errorReason, &t.CreatedAt, &startedAt, &finishedAt); err != nil {
		return session.Task{}, false
	}
	if errorReason.Valid {
		t.ErrorReason = &errorReason.String
	}
	if startedAt.Valid {
		v := startedAt.Time
		t.StartedAt = &v
	}
	if finishedAt.Valid {
		v := finishedAt.Time
		t.FinishedAt = &v
	}
	if err := unmarshalJSON(inputJSON, &t.Input); err != nil {
		return session.Task{}, false
	}
	if err := unmarshalJSON(resultJSON, &t.Result); err != nil {
		return session.Task{}, false
	}
	return t, true
}

// ListSessions 按 id 升序返回全部会话。
func (s *SessionStore) ListSessions(ctx context.Context) []session.Session {
	rows, err := s.db.db.QueryContext(ctx, sessionListSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()

	out := make([]session.Session, 0)
	for rows.Next() {
		var (
			sess       session.Session
			identityID sql.NullString
			ctxJSON    []byte
		)
		if err := rows.Scan(&sess.ID, &sess.Channel, &sess.ChannelRef, &identityID, &sess.Status, &ctxJSON, &sess.CreatedAt, &sess.LastActiveAt); err != nil {
			return nil
		}
		sess.IdentityID = identityID.String
		if err := unmarshalJSON(ctxJSON, &sess.Context); err != nil {
			return nil
		}
		out = append(out, sess)
	}
	return out
}

// ListTasks 按 id 升序返回全部任务。
func (s *SessionStore) ListTasks(ctx context.Context) []session.Task {
	rows, err := s.db.db.QueryContext(ctx, taskListSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()

	out := make([]session.Task, 0)
	for rows.Next() {
		var (
			t           session.Task
			inputJSON   []byte
			resultJSON  []byte
			errorReason sql.NullString
			startedAt   sql.NullTime
			finishedAt  sql.NullTime
		)
		if err := rows.Scan(&t.ID, &t.SessionID, &t.Intent, &t.Status, &inputJSON, &resultJSON, &errorReason, &t.CreatedAt, &startedAt, &finishedAt); err != nil {
			return nil
		}
		if errorReason.Valid {
			t.ErrorReason = &errorReason.String
		}
		if startedAt.Valid {
			v := startedAt.Time
			t.StartedAt = &v
		}
		if finishedAt.Valid {
			v := finishedAt.Time
			t.FinishedAt = &v
		}
		if err := unmarshalJSON(inputJSON, &t.Input); err != nil {
			return nil
		}
		if err := unmarshalJSON(resultJSON, &t.Result); err != nil {
			return nil
		}
		out = append(out, t)
	}
	return out
}

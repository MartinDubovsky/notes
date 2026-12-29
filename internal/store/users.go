package store

import (
	"context"
	"database/sql"
	"time"
)

type User struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	Admin      bool   `json:"admin"`
	Disabled   bool   `json:"disabled"`
	TOTP       bool   `json:"totp"`
	CreatedAt  int64  `json:"createdAt"`
	Usage      int64  `json:"usage"`
	PassHash   string `json:"-"`
	TOTPSecret []byte `json:"-"`
	TOTPLast   int64  `json:"-"`
}

const userCols = `u.id, u.username, u.is_admin, u.disabled, u.totp_on, u.created_at, u.pass_hash, u.totp_secret, u.totp_last,
  (SELECT COALESCE(SUM(size), 0) FROM files f WHERE f.user_id = u.id)`

func scanUser(row interface{ Scan(...any) error }, extra ...any) (*User, error) {
	var u User
	dst := append([]any{&u.ID, &u.Username, &u.Admin, &u.Disabled, &u.TOTP, &u.CreatedAt, &u.PassHash, &u.TOTPSecret, &u.TOTPLast, &u.Usage}, extra...)
	if err := row.Scan(dst...); err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&n)
	return n == 1, err
}

func insertUser(tx *sql.Tx, u *User) error {
	var taken bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM users WHERE username = ?)", u.Username).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return ErrExists
	}
	u.CreatedAt = nowMS()
	_, err := tx.Exec("INSERT INTO users (id, username, pass_hash, is_admin, created_at) VALUES (?, ?, ?, ?, ?)",
		u.ID, u.Username, u.PassHash, u.Admin, u.CreatedAt)
	return err
}

// CreateFirstUser makes the administrator. It fails once any account exists.
func (s *Store) CreateFirstUser(ctx context.Context, u *User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var any bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM users)").Scan(&any); err != nil {
			return err
		}
		if any {
			return ErrExists
		}
		u.Admin = true
		return insertUser(tx, u)
	})
}

func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users u WHERE u.username = ?", name))
}

func (s *Store) UserByID(ctx context.Context, id string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users u WHERE u.id = ?", id))
}

func (s *Store) Users(ctx context.Context) ([]*User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userCols+" FROM users u ORDER BY u.created_at")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []*User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// SetPassword changes the password, ends every session except keep and cancels reset links.
func (s *Store) SetPassword(ctx context.Context, userID, hash, keep string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return setPassword(tx, userID, hash, keep) })
}

func setPassword(tx *sql.Tx, userID, hash, keep string) error {
	if err := affected(tx.Exec("UPDATE users SET pass_hash = ? WHERE id = ?", hash, userID)); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM links WHERE user_id = ?", userID); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM sessions WHERE user_id = ? AND id <> ?", userID, keep)
	return err
}

func (s *Store) SetDisabled(ctx context.Context, userID string, disabled bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := affected(tx.Exec("UPDATE users SET disabled = ? WHERE id = ?", disabled, userID)); err != nil {
			return err
		}
		if !disabled {
			return nil
		}
		if _, err := tx.Exec("DELETE FROM links WHERE user_id = ?", userID); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM sessions WHERE user_id = ?", userID)
		return err
	})
}

func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM users WHERE id = ?", userID))
}

// SetTOTPSecret stores a secret that is not in force until EnableTOTP.
func (s *Store) SetTOTPSecret(ctx context.Context, userID string, secret []byte) error {
	return affected(s.db.ExecContext(ctx, "UPDATE users SET totp_secret = ?, totp_last = 0 WHERE id = ? AND totp_on = 0", secret, userID))
}

func (s *Store) EnableTOTP(ctx context.Context, userID string, step int64, codes [][]byte) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := affected(tx.Exec("UPDATE users SET totp_on = 1, totp_last = ? WHERE id = ? AND totp_on = 0 AND totp_secret IS NOT NULL", step, userID)); err != nil {
			return err
		}
		for _, c := range codes {
			if _, err := tx.Exec("INSERT INTO recovery_codes VALUES (?, ?)", userID, c); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DisableTOTP(ctx context.Context, userID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return disableTOTP(tx, userID) })
}

func disableTOTP(tx *sql.Tx, userID string) error {
	if _, err := tx.Exec("DELETE FROM recovery_codes WHERE user_id = ?", userID); err != nil {
		return err
	}
	return affected(tx.Exec("UPDATE users SET totp_on = 0, totp_secret = NULL, totp_last = 0 WHERE id = ?", userID))
}

// UseTOTPStep records a used step, so that two parallel logins cannot share a code.
func (s *Store) UseTOTPStep(ctx context.Context, userID string, step int64) error {
	return affected(s.db.ExecContext(ctx, "UPDATE users SET totp_last = ? WHERE id = ? AND totp_last < ?", step, userID, step))
}

func (s *Store) UseRecoveryCode(ctx context.Context, userID string, hash []byte) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id = ? AND hash = ?", userID, hash))
}

type Session struct {
	ID        string `json:"id"`
	UserID    string `json:"-"`
	CreatedAt int64  `json:"createdAt"`
	SeenAt    int64  `json:"seenAt"`
	IP        string `json:"ip"`
	Agent     string `json:"agent"`
	Current   bool   `json:"current"`
}

const (
	SessionIdle = 30 * 24 * time.Hour
	SessionMax  = 180 * 24 * time.Hour
)

func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, ses *Session) error {
	ses.CreatedAt = nowMS()
	ses.SeenAt = ses.CreatedAt
	_, err := s.db.ExecContext(ctx, "INSERT INTO sessions VALUES (?, ?, ?, ?, ?, ?, ?)",
		tokenHash, ses.ID, ses.UserID, ses.CreatedAt, ses.SeenAt, ses.IP, ses.Agent)
	return err
}

// SessionUser finds the live session of an account that is not disabled.
func (s *Store) SessionUser(ctx context.Context, tokenHash []byte, ip string) (*User, *Session, error) {
	now := nowMS()
	ses := Session{Current: true}
	u, err := scanUser(s.db.QueryRowContext(ctx, "SELECT "+userCols+`, s.id, s.created_at, s.seen_at, s.ip, s.agent
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND u.disabled = 0 AND s.seen_at > ? AND s.created_at > ?`,
		tokenHash, now-SessionIdle.Milliseconds(), now-SessionMax.Milliseconds()),
		&ses.ID, &ses.CreatedAt, &ses.SeenAt, &ses.IP, &ses.Agent)
	if err != nil {
		return nil, nil, err
	}
	ses.UserID = u.ID
	if now-ses.SeenAt > (10*time.Minute).Milliseconds() || ses.IP != ip {
		if _, err := s.db.ExecContext(ctx, "UPDATE sessions SET seen_at = ?, ip = ? WHERE id = ?", now, ip, ses.ID); err != nil {
			return nil, nil, err
		}
	}
	return u, &ses, nil
}

func (s *Store) Sessions(ctx context.Context, userID string) ([]*Session, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, created_at, seen_at, ip, agent FROM sessions WHERE user_id = ? AND seen_at > ? ORDER BY seen_at DESC",
		userID, nowMS()-SessionIdle.Milliseconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*Session{}
	for rows.Next() {
		var x Session
		if err := rows.Scan(&x.ID, &x.CreatedAt, &x.SeenAt, &x.IP, &x.Agent); err != nil {
			return nil, err
		}
		list = append(list, &x)
	}
	return list, rows.Err()
}

func (s *Store) DeleteSession(ctx context.Context, userID, id string) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND id = ?", userID, id))
}

// EndAllSessions signs everyone out and cancels all links, for use after a restore.
func (s *Store) EndAllSessions(ctx context.Context) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM sessions"); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM links")
		return err
	})
}

// Link is a single-use link: an invitation, or a password reset when UserID is set.
type Link struct {
	ID        string `json:"id"`
	UserID    string `json:"userId,omitempty"`
	Username  string `json:"username,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

func (s *Store) CreateLink(ctx context.Context, tokenHash []byte, l *Link, ttl time.Duration) error {
	l.CreatedAt = nowMS()
	l.ExpiresAt = l.CreatedAt + ttl.Milliseconds()
	var uid any
	if l.UserID != "" {
		uid = l.UserID
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO links VALUES (?, ?, ?, ?, ?)", tokenHash, l.ID, uid, l.CreatedAt, l.ExpiresAt)
	return err
}

const linkQuery = `SELECT l.id, COALESCE(l.user_id, ''), COALESCE(u.username, ''), l.created_at, l.expires_at
	FROM links l LEFT JOIN users u ON u.id = l.user_id WHERE l.expires_at > ?`

func (s *Store) LinkByToken(ctx context.Context, tokenHash []byte) (*Link, error) {
	var l Link
	err := s.db.QueryRowContext(ctx, linkQuery+" AND l.token_hash = ?", nowMS(), tokenHash).
		Scan(&l.ID, &l.UserID, &l.Username, &l.CreatedAt, &l.ExpiresAt)
	return &l, notFound(err)
}

func (s *Store) Links(ctx context.Context) ([]*Link, error) {
	rows, err := s.db.QueryContext(ctx, linkQuery+" ORDER BY l.created_at DESC", nowMS())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*Link{}
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.ID, &l.UserID, &l.Username, &l.CreatedAt, &l.ExpiresAt); err != nil {
			return nil, err
		}
		list = append(list, &l)
	}
	return list, rows.Err()
}

func (s *Store) DeleteLink(ctx context.Context, id string) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM links WHERE id = ?", id))
}

// AcceptInvite spends the link and creates the account in one step.
func (s *Store) AcceptInvite(ctx context.Context, linkID string, u *User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := affected(tx.Exec("DELETE FROM links WHERE id = ? AND user_id IS NULL AND expires_at > ?", linkID, nowMS())); err != nil {
			return err
		}
		return insertUser(tx, u)
	})
}

// AcceptReset spends every reset link of the account, sets the password, turns off the second factor and ends all sessions.
func (s *Store) AcceptReset(ctx context.Context, linkID, userID, hash string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := affected(tx.Exec("DELETE FROM links WHERE id = ? AND user_id = ? AND expires_at > ?", linkID, userID, nowMS())); err != nil {
			return err
		}
		if err := disableTOTP(tx, userID); err != nil {
			return err
		}
		return setPassword(tx, userID, hash, "")
	})
}

// PurgeAuth removes expired sessions and links.
func (s *Store) PurgeAuth(ctx context.Context) error {
	now := nowMS()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE seen_at < ? OR created_at < ?",
		now-SessionIdle.Milliseconds(), now-SessionMax.Milliseconds()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM links WHERE expires_at < ?", now)
	return err
}

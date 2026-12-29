package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"notes/internal/auth"
	"notes/internal/backup"
	"notes/internal/store"
)

func (s *Server) users(w http.ResponseWriter, r *http.Request, _ *session) error {
	users, err := s.st.Users(r.Context())
	if err != nil {
		return err
	}
	links, err := s.st.Links(r.Context())
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"users": users, "links": links, "quota": s.cfg.Quota})
}

// The token sits behind #, so it never reaches a server or proxy log.
func (s *Server) newLink(w http.ResponseWriter, r *http.Request, userID, route string, ttl time.Duration) error {
	token := auth.NewToken()
	l := &store.Link{ID: auth.NewID(), UserID: userID}
	if err := s.st.CreateLink(r.Context(), auth.HashToken(token), l, ttl); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"url": s.cfg.PublicURL.String() + "/#/" + route + "/" + token, "expiresAt": l.ExpiresAt})
}

func (s *Server) invite(w http.ResponseWriter, r *http.Request, ses *session) error {
	slog.Info("invitation created", "by", ses.user.Username)
	return s.newLink(w, r, "", "invite", 7*24*time.Hour)
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request, _ *session) error {
	if err := s.st.DeleteLink(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) resetUser(w http.ResponseWriter, r *http.Request, ses *session) error {
	if err := s.passwordOnly(w, r, ses); err != nil {
		return err
	}
	u, err := s.st.UserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	slog.Info("reset link created", "by", ses.user.Username, "user", u.Username)
	return s.newLink(w, r, u.ID, "reset", 24*time.Hour)
}

// other finds the account to act on. Administrators cannot lock themselves out.
func (s *Server) other(r *http.Request, ses *session) (*store.User, error) {
	u, err := s.st.UserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if u.ID == ses.user.ID {
		return nil, errForbidden
	}
	return u, nil
}

func (s *Server) disableUser(w http.ResponseWriter, r *http.Request, ses *session) error {
	var in struct{ Disabled bool }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	u, err := s.other(r, ses)
	if err != nil {
		return err
	}
	if err := s.st.SetDisabled(r.Context(), u.ID, in.Disabled); err != nil {
		return err
	}
	slog.Info("account changed", "by", ses.user.Username, "user", u.Username, "disabled", in.Disabled)
	return ok(w)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request, ses *session) error {
	if err := s.passwordOnly(w, r, ses); err != nil {
		return err
	}
	u, err := s.other(r, ses)
	if err != nil {
		return err
	}
	if err := s.st.DeleteUser(r.Context(), u.ID); err != nil {
		return err
	}
	slog.Info("account deleted", "by", ses.user.Username, "user", u.Username)
	if err := s.files.RemoveUser(u.ID); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) backupStatus(w http.ResponseWriter, r *http.Request, _ *session) error {
	st, err := s.backup.Status(r.Context())
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, st)
}

// backupRun answers at once; the client watches the status.
func (s *Server) backupRun(w http.ResponseWriter, r *http.Request, _ *session) error {
	st, err := s.backup.Status(r.Context())
	if err != nil {
		return err
	}
	if !st.Running {
		go func() {
			if err := s.backup.Run(context.Background()); err != nil && !errors.Is(err, backup.ErrBusy) {
				slog.Error("manual backup", "error", err)
			}
		}()
	}
	return ok(w)
}

func (s *Server) backupKey(w http.ResponseWriter, r *http.Request, ses *session) error {
	if err := s.passwordOnly(w, r, ses); err != nil {
		return err
	}
	key := s.backup.Key()
	if key == "" {
		return errNotFound
	}
	if err := s.backup.MarkKeyShown(r.Context()); err != nil {
		return err
	}
	slog.Info("backup key shown", "by", ses.user.Username)
	return reply(w, http.StatusOK, map[string]string{"key": key})
}

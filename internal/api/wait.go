package api

import (
	"context"
	"fmt"
	"time"

	"github.com/exodushost/exodus/internal/i18n"
)

// PollInterval is how often the wait helpers re-read state.
var PollInterval = 3 * time.Second

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// WaitServer polls until no operation runs on the server, then checks that
// it ended up in status want ("" accepts any settled status).
func (c *Client) WaitServer(ctx context.Context, id, want string) (*Server, error) {
	for {
		s, err := c.GetServer(ctx, id)
		if err != nil {
			return nil, err
		}
		if !s.Busy() {
			if s.Status == "error" {
				msg := i18n.T("операция завершилась ошибкой", "the operation failed")
				if s.LastError != nil && *s.LastError != "" {
					msg = *s.LastError
				}
				return s, fmt.Errorf(i18n.T("сервер %s: %s", "server %s: %s"), s.Name, msg)
			}
			if want != "" && s.Status != want {
				return s, fmt.Errorf(i18n.T("сервер %s в статусе %s, ожидался %s", "server %s is %s, expected %s"), s.Name, s.Status, want)
			}
			return s, nil
		}
		if err := sleep(ctx, PollInterval); err != nil {
			return s, err
		}
	}
}

// WaitServerGone polls until the server is deleted.
func (c *Client) WaitServerGone(ctx context.Context, id string) error {
	for {
		s, err := c.GetServer(ctx, id)
		if IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if s.Status == "deleted" {
			return nil
		}
		if s.Status == "error" {
			msg := i18n.T("удаление не удалось", "the deletion failed")
			if s.LastError != nil {
				msg = *s.LastError
			}
			return fmt.Errorf(i18n.T("сервер %s: %s", "server %s: %s"), s.Name, msg)
		}
		if err := sleep(ctx, PollInterval); err != nil {
			return err
		}
	}
}

// WaitVPC polls until the VPC is ready (or gone, when deleting).
func (c *Client) WaitVPC(ctx context.Context, id string, deleting bool) (*VPC, error) {
	for {
		all, err := c.VPCs(ctx)
		if err != nil {
			return nil, err
		}
		var v *VPC
		for i := range all {
			if all[i].ID == id {
				v = &all[i]
			}
		}
		switch {
		case v == nil && deleting:
			return nil, nil
		case v == nil:
			return nil, &APIError{Status: 404, Code: "not_found", Message: i18n.T("сеть VPC не найдена", "VPC network not found")}
		case v.Status == "error":
			msg := i18n.T("ошибка", "error")
			if v.LastError != nil {
				msg = *v.LastError
			}
			return v, fmt.Errorf(i18n.T("сеть %s: %s", "network %s: %s"), v.Name, msg)
		case v.Status == "ready" && !deleting:
			return v, nil
		case v.Status == "deleted" && deleting:
			return v, nil
		}
		if err := sleep(ctx, PollInterval); err != nil {
			return v, err
		}
	}
}

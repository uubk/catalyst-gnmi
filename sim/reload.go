package sim

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// reloadCommand runs "reload", "reload in", "reload cancel" and "show
// reload". A reload asks whether to save where config mode was entered
// since the last save, and then to confirm.
func (c *conn) reloadCommand(cmd string) (known, quit bool, err error) {
	s := c.sw
	switch {
	case cmd == cmdShowReload:
		s.mu.Lock()
		at := s.reloadAt
		s.mu.Unlock()
		if at.IsZero() {
			return true, false, c.print(noReload)
		}
		return true, false, c.print(s.scheduled(at) + reloadReason)
	case cmd == cmdReloadCancel:
		s.mu.Lock()
		was := s.reloadAt
		s.reloadAt = time.Time{}
		s.mu.Unlock()
		if was.IsZero() {
			return true, false, c.print(noReloadToStop)
		}
		return true, false, c.print(reloadAborted)
	case cmd == cmdReload, strings.HasPrefix(cmd, cmdReloadIn):
	default:
		return false, false, nil
	}
	var in time.Duration
	if rest, ok := strings.CutPrefix(cmd, cmdReloadIn); ok {
		hours, minutes, colon := strings.Cut(rest, ":")
		if !colon {
			hours, minutes = "0", rest
		}
		h, herr := strconv.Atoi(hours)
		m, merr := strconv.Atoi(minutes)
		if herr != nil || merr != nil || h*60+m <= 0 {
			return true, false, c.unknown(cmd)
		}
		in = time.Duration(h*60+m) * time.Minute
	}
	s.mu.Lock()
	modified := s.modified
	s.mu.Unlock()
	if modified {
		if err := c.print(saveQuestion); err != nil {
			return true, false, err
		}
		// Ctrl-C leaves the question and the command.
		b, err := c.r.Peek(1)
		if err != nil {
			return true, true, err
		}
		if b[0] == keyBreak {
			_, _ = c.r.Discard(1)
			return true, false, c.print("\n")
		}
		answer, err := c.readLine(true)
		if err != nil {
			return true, true, err
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(answer)), "y") {
			s.mu.Lock()
			s.startup, s.modified = s.printed(), false
			s.saves++
			s.mu.Unlock()
		}
	}
	at := s.now().Add(in)
	text := reloadQuestion
	if in > 0 {
		text = s.scheduled(at) + text
	}
	if err := c.print(text); err != nil {
		return true, false, err
	}
	key, err := c.key()
	if err != nil {
		return true, true, err
	}
	if key != 'y' && key != '\r' && key != '\n' {
		return true, false, nil
	}
	if in > 0 {
		s.mu.Lock()
		s.reloadAt = at
		s.mu.Unlock()
		return true, false, nil
	}
	s.Reload()
	return true, true, nil
}

// scheduled is the line that tells of the reload at at.
func (s *Switch) scheduled(at time.Time) string {
	minutes := int((at.Sub(s.now()) + time.Minute - 1) / time.Minute)
	return fmt.Sprintf(reloadScheduled, at.UTC().Format(reloadLayout), minutes)
}

// Reload restarts the switch: it runs its saved configuration and the
// image it boots, drops any rollback and scheduled reload, and closes
// every connection.
func (s *Switch) Reload() {
	s.mu.Lock()
	s.config()
	s.load(s.startup)
	s.start()
	s.pending, s.sticky, s.modified, s.reloadAt = nil, nil, false, time.Time{}
	s.booted = s.now()
	s.boots++
	if s.Flash != nil {
		s.Flash.boot()
	}
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	for c := range conns {
		c.Close()
	}
}

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Never expose the topic URL, encrypted message, or proxy credentials in errors.
type relayFailure struct {
	why   string
	stop  bool
	delay time.Duration
}

func (e *relayFailure) Error() string { return "ntfy.sh • " + e.why }
func networkFailure(err error) *relayFailure {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var n net.Error
	switch {
	case errors.As(err, &cert):
		return &relayFailure{why: "не удалось проверить сертификат TLS", stop: true}
	case errors.As(err, &dns):
		return &relayFailure{why: "ошибка DNS"}
	case errors.As(err, &n) && n.Timeout():
		return &relayFailure{why: "время ожидания истекло"}
	default:
		return &relayFailure{why: "соединение прервано"}
	}
}
func statusFailure(r *http.Response) *relayFailure {
	code := r.StatusCode
	e := &relayFailure{why: fmt.Sprintf("HTTP %d", code), stop: code < 500 && code != 408 && code != 429}
	switch code {
	case 429:
		e.why += " — лимит запросов"
		e.delay = 10 * time.Second
	case 403, 401:
		e.why += " — доступ запрещён"
	case 502, 503, 504:
		e.why += " — сервис временно недоступен"
	}
	v := r.Header.Get("Retry-After")
	if n, err := strconv.ParseUint(v, 10, 31); err == nil {
		e.delay = time.Duration(n) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		e.delay = time.Until(t)
	}
	return e
}
func (m mailbox) request(ctx context.Context, body string) ([]signal, error) {
	var failure *relayFailure
	for attempt := 0; attempt <= 4; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt > 0 {
			d := time.Second << (attempt - 1)
			if failure.delay > d {
				d = failure.delay
			}
			if d > 60*time.Second {
				return nil, failure
			}
			if m.note != nil {
				m.note(fmt.Sprintf("%s. Повтор %d/4 через %d с", failure.Error(), attempt, int(d.Seconds())))
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(d):
			}
		}
		var out []signal
		out, failure = m.once(ctx, body)
		if failure == nil {
			if attempt > 0 && m.note != nil {
				m.note("Сервис ответил. Ждём обмена с другом…")
			}
			return out, nil
		}
		if failure.stop {
			break
		}
	}
	return nil, failure
}
func (m mailbox) once(ctx context.Context, body string) ([]signal, *relayFailure) {
	method, url := "GET", m.base+"/json?poll=1&since=5m&nonce="+token(8)
	if body != "" {
		method, url = "POST", m.base
	}
	req, e := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if e != nil {
		return nil, &relayFailure{why: "ошибка адреса сервиса", stop: true}
	}
	req.Header.Set("Cache-Control", "no-cache")
	if body != "" {
		req.Header.Set("Firebase", "no")
		req.Header.Set("Content-Type", "text/plain")
	}
	res, e := signalClient.Do(req)
	if e != nil {
		return nil, networkFailure(e)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, statusFailure(res)
	}
	if body != "" {
		io.Copy(io.Discard, io.LimitReader(res.Body, 8192))
		return nil, nil
	}
	return m.decode(res.Body)
}

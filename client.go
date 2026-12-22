// Package healthchecks reports check results to Healthchecks.io.
package healthchecks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/tessellated-io/pickaxe/log"
)

// HealthClient reports to Healthchecks.io. Canceling the context aborts
// any in-flight request, including an optional upsert before a ping.
type HealthClient interface {
	UpsertCheck(ctx context.Context, slug string) error

	SendSuccess(ctx context.Context, slug string) error
	SendFailure(ctx context.Context, slug string) error
}

type CreateCheckPayload struct {
	Name     string   `json:"name"`
	Slug     string   `json:"slug"`
	Timeout  int      `json:"timeout"`
	Grace    int      `json:"grace"`
	Unique   []string `json:"unique"`
	Channels string   `json:"channels"`
}

type healthClient struct {
	pingKey         string
	apiKey          string
	createNewChecks bool

	// How long healthchecks.io waits for the next ping before considering the check late, and the extra allowance after that before
	// it alerts. Sent to the API in whole seconds.
	timeout     time.Duration
	gracePeriod time.Duration

	client *http.Client
	logger *log.Logger
}

var _ HealthClient = (*healthClient)(nil)

func NewHealthClient(logger *log.Logger, apiKey, pingKey string, createNewChecks bool, timeout, gracePeriod time.Duration) HealthClient {
	prefixedLogger := logger.ApplyPrefix("[HEALTHCHECKS] 🩺")

	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	return &healthClient{
		pingKey:         pingKey,
		apiKey:          apiKey,
		createNewChecks: createNewChecks,
		timeout:         timeout,
		gracePeriod:     gracePeriod,
		client:          client,
		logger:          prefixedLogger,
	}
}

func (hc *healthClient) SendSuccess(ctx context.Context, slug string) error {
	logger := hc.logger.With("slug", slug)
	logger.Info("sending success")

	return hc.ping(ctx, slug, fmt.Sprintf("https://hc-ping.com/%s/%s", hc.pingKey, slug), logger)
}

func (hc *healthClient) SendFailure(ctx context.Context, slug string) error {
	logger := hc.logger.With("slug", slug)
	logger.Info("sending failure")

	return hc.ping(ctx, slug, fmt.Sprintf("https://hc-ping.com/%s/%s/fail", hc.pingKey, slug), logger)
}

// ping upserts the check if configured, then sends the signal.
func (hc *healthClient) ping(ctx context.Context, slug, url string, logger *log.Logger) error {
	if hc.createNewChecks {
		err := hc.UpsertCheck(ctx, slug)
		if err != nil {
			return err
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}

	resp, err := hc.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("unexpected HTTP status pinging check %q: %d", slug, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	logger.Debug("got response from ping", "response", string(body), "status", resp.StatusCode)

	return nil
}

func (hc *healthClient) UpsertCheck(ctx context.Context, slug string) error {
	url := "https://healthchecks.io/api/v3/checks/"
	createCheckPayload := &CreateCheckPayload{
		Name:     slug,
		Slug:     slug,
		Timeout:  int(hc.timeout.Seconds()),
		Grace:    int(hc.gracePeriod.Seconds()),
		Unique:   []string{"name", "slug"},
		Channels: "*",
	}

	payload, err := json.Marshal(createCheckPayload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(payload))
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", hc.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := hc.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected code from HTTP to %s: HTTP %d", url, resp.StatusCode)
	}
	return nil
}

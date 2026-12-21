package privateapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	BaseURL          = "https://api.granola.ai"
	maxResponseBytes = 64 << 20
)

type Client struct {
	HTTP          *http.Client
	BaseURL       string
	AccessToken   string
	ClientVersion string
	Platform      string
	WorkspaceID   string
}

func (c Client) post(ctx context.Context, endpoint string, input any, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cmp.Or(c.BaseURL, BaseURL)+endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if c.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Client-Version", cmp.Or(c.ClientVersion, "auto"))
	req.Header.Set("X-Granola-Platform", cmp.Or(c.Platform, "darwin"))
	if c.WorkspaceID != "" {
		req.Header.Set("X-Granola-Workspace-Id", c.WorkspaceID)
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return err
	}
	if len(b) > maxResponseBytes {
		return errors.New("granola private API response exceeds size limit")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return APIError{StatusCode: resp.StatusCode}
	}
	if err := json.Unmarshal(b, output); err != nil {
		return fmt.Errorf("decode %s: %w", endpoint, err)
	}
	return nil
}

type APIError struct {
	StatusCode int
}

func (e APIError) Error() string {
	return fmt.Sprintf("granola api returned %d", e.StatusCode)
}

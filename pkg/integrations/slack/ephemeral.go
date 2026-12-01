package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// slackAPI is the root of Slack's Web API.
const slackAPI = "https://slack.com/api"

// HTTPEphemeral posts ephemeral messages through Slack's Web API with the
// client's bot token. The token may be empty when client adds it itself, as
// a client that signs in with OAuth does.
type HTTPEphemeral struct {
	base, token string
	client      *http.Client
}

var _ EphemeralAPI = (*HTTPEphemeral)(nil)

// NewHTTPEphemeral returns an EphemeralAPI over client, or
// http.DefaultClient when client is nil.
func NewHTTPEphemeral(token string, client *http.Client) *HTTPEphemeral {
	if client == nil {
		client = http.DefaultClient
	}
	return &HTTPEphemeral{base: slackAPI, token: token, client: client}
}

// PostEphemeral implements EphemeralAPI: chat.postEphemeral.
func (a *HTTPEphemeral) PostEphemeral(ctx context.Context, m Ephemeral) error {
	if m.Channel == "" || m.User == "" || strings.TrimSpace(m.Text) == "" {
		return errors.New("slack: an ephemeral message needs a channel, a user and text")
	}
	in := map[string]any{"channel": m.Channel, "user": m.User, "text": m.Text, "mrkdwn": true}
	if m.ThreadTS != "" {
		in["thread_ts"] = m.ThreadTS
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+"/chat.postEphemeral", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("slack: chat.postEphemeral: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxSlackBody))
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &out) != nil || !out.OK {
		return fmt.Errorf("slack: chat.postEphemeral answered %d %s", resp.StatusCode, safeCode(out.Error))
	}
	return nil
}

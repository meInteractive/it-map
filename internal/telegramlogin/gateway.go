package telegramlogin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

var errGateway = errors.New("telegram gateway unavailable")

type Gateway interface {
	Send(context.Context, string) (string, error)
	Verify(context.Context, string, string) (bool, error)
}

type Client struct {
	Token string
}

type gatewayResponse struct {
	OK     bool `json:"ok"`
	Result struct {
		RequestID          string `json:"request_id"`
		VerificationStatus struct {
			Status string `json:"status"`
		} `json:"verification_status"`
	} `json:"result"`
}

func (c Client) call(ctx context.Context, method string, payload map[string]any) (gatewayResponse, error) {
	var result gatewayResponse
	body, err := json.Marshal(payload)
	if err != nil {
		return result, errGateway
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://gatewayapi.telegram.org/"+method, bytes.NewReader(body))
	if err != nil {
		return result, errGateway
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return result, errGateway
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&result) != nil || !result.OK {
		return result, errGateway
	}
	return result, nil
}

func (c Client) Send(ctx context.Context, phone string) (string, error) {
	result, err := c.call(ctx, "sendVerificationMessage", map[string]any{"phone_number": phone, "code_length": 6, "ttl": 300})
	if err != nil || len(result.Result.RequestID) == 0 || len(result.Result.RequestID) > 128 {
		return "", errGateway
	}
	return result.Result.RequestID, nil
}

func (c Client) Verify(ctx context.Context, requestID, code string) (bool, error) {
	result, err := c.call(ctx, "checkVerificationStatus", map[string]any{"request_id": requestID, "code": code})
	return result.Result.RequestID == requestID && result.Result.VerificationStatus.Status == "code_valid", err
}

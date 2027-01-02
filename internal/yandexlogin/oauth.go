package yandexlogin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const CallbackPath = "/api/session/yandex/callback"

var (
	ErrLogin       = errors.New("Yandex ID login unavailable")
	subjectPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type OAuth struct {
	clientID, secret, callback string
	client                     *http.Client
}

func NewOAuth(clientID, secret, callback string) (OAuth, error) {
	u, err := url.Parse(callback)
	if err != nil || u.Hostname() == "" || u.Scheme != "https" || u.Path != CallbackPath ||
		u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil ||
		strings.TrimSpace(clientID) == "" || strings.TrimSpace(secret) == "" {
		return OAuth{}, ErrLogin
	}
	return OAuth{clientID: clientID, secret: secret, callback: callback, client: &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func Token() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func digest(value string) []byte {
	hash := sha256.Sum256([]byte(value))
	return hash[:]
}

func (o OAuth) Authorize(state, verifier string) string {
	query := url.Values{
		"client_id": {o.clientID}, "response_type": {"code"}, "redirect_uri": {o.callback},
		"state": {state}, "scope": {"login:info"}, "force_confirm": {"yes"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(digest(verifier))},
		"code_challenge_method": {"S256"},
	}
	return "https://oauth.yandex.ru/authorize?" + query.Encode()
}

func (o OAuth) Subject(ctx context.Context, code, verifier string) (string, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {o.callback}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth.yandex.ru/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", ErrLogin
	}
	req.SetBasicAuth(o.clientID, o.secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		Access string `json:"access_token"`
	}
	if err := o.read(req, &token); err != nil || token.Access == "" {
		return "", ErrLogin
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, "https://login.yandex.ru/info?format=json", nil)
	if err != nil {
		return "", ErrLogin
	}
	req.Header.Set("Authorization", "OAuth "+token.Access)
	var info struct {
		ID       string `json:"id"`
		ClientID string `json:"client_id"`
	}
	if err := o.read(req, &info); err != nil || info.ClientID != o.clientID || !subjectPattern.MatchString(info.ID) {
		return "", ErrLogin
	}
	return info.ID, nil
}

func (o OAuth) read(req *http.Request, output any) error {
	resp, err := o.client.Do(req)
	if err != nil {
		return ErrLogin
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrLogin
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(output)
}

package httpapi

import (
	"context"
	"errors"
	"html/template"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/lemito/Santa/go/internal/app"
	"go.uber.org/zap"
)

type User struct {
	ID          string
	Email       string
	DisplayName string
}
type Session struct {
	User *User
	CSRF string
}
type Auth interface {
	Session(*http.Request) (*Session, error)
	Register(context.Context, string, string, string) error
	Login(context.Context, string, string) (*User, error)
	Logout(context.Context, *http.Request) error
	ValidateCSRF(*http.Request) error
}
type Game struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	State            string `json:"state"`
	Version          int64  `json:"version"`
	Owner            bool   `json:"owner"`
	ParticipantCount int    `json:"participantCount"`
}
type Configuration struct {
	Version      int64         `json:"version"`
	Emails       []string      `json:"emails"`
	Participants []Participant `json:"participants"`
	Exclusions   []Pair        `json:"exclusions"`
}
type Participant struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}
type Pair struct {
	First  string `json:"first"`
	Second string `json:"second"`
}
type Recipient struct {
	Name        string        `json:"name"`
	Email       string        `json:"email"`
	MessageHTML template.HTML `json:"messageHtml"`
}
type Message struct {
	Markdown string        `json:"markdown"`
	HTML     template.HTML `json:"html"`
}
type PublishRequest struct {
	Version    int64  `json:"version"`
	RequestKey string `json:"requestKey"`
}
type GameService interface {
	List(context.Context, *User) ([]Game, error)
	Get(context.Context, *User, string) (Game, error)
	Configuration(context.Context, *User, string) (Configuration, error)
	Create(context.Context, *User, string) (string, error)
	Configure(context.Context, *User, string, Configuration, int64) error
	Publish(context.Context, *User, string, PublishRequest) error
	Close(context.Context, *User, string, app.GiftGraphVisibility) error
	GiftGraph(context.Context, *User, string) (app.GiftCycles, error)
	Assignment(context.Context, *User, string) (Recipient, error)
	MyMessage(context.Context, *User, string) (Message, error)
	SetMessage(context.Context, *User, string, string) error
	MyRecipientMessage(context.Context, *User, string) (Message, error)
	SetRecipientMessage(context.Context, *User, string, string) error
	MessageFromSanta(context.Context, *User, string) (Message, error)
}
type Server struct {
	Auth           Auth
	Games          GameService
	Rate           *RateLimiter
	Static         http.Handler
	Templates      *Templates
	DrawGate       chan struct{}
	BodyLimit      int64
	MaxInFlight    int
	TrustedProxies []*net.IPNet
	PublicOrigin   string
	RatePolicy     RatePolicy
	Ready          func(context.Context) bool
	Logger         *zap.Logger
}
type RateLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

type RateDecision struct {
	Allowed    bool
	RetryAfter time.Duration
}
type RatePolicy struct {
	Limit  int
	Window time.Duration
}

const defaultRateLimiterMaxKeys = 10000

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{hits: map[string][]time.Time{}}
}
func (r *RateLimiter) Allow(key string, policy RatePolicy, now time.Time) RateDecision {
	if r == nil {
		return RateDecision{Allowed: true}
	}
	if key == "" || policy.Limit <= 0 || policy.Window <= 0 {
		return RateDecision{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.hits[key]
	i := 0
	for i < len(old) && now.Sub(old[i]) >= policy.Window {
		i++
	}
	old = old[i:]
	if len(old) >= policy.Limit {
		return RateDecision{RetryAfter: old[0].Add(policy.Window).Sub(now)}
	}
	if _, exists := r.hits[key]; !exists && len(r.hits) >= defaultRateLimiterMaxKeys {
		var oldestKey string
		var oldest time.Time
		for candidate, times := range r.hits {
			if len(times) == 0 {
				oldestKey = candidate
				break
			}
			if oldestKey == "" || times[0].Before(oldest) {
				oldestKey, oldest = candidate, times[0]
			}
		}
		if oldestKey != "" {
			delete(r.hits, oldestKey)
		}
	}
	r.hits[key] = append(old, now)
	return RateDecision{Allowed: true}
}

var ErrUnauthorized = errors.New("unauthorized")
var ErrForbidden = errors.New("forbidden")
var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")
var ErrValidation = errors.New("validation")
var ErrAuthUnavailable = errors.New("auth unavailable")

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func parseExclusions(raw string) ([]Pair, error) {
	var pairs []Pair
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) != 2 {
			return nil, errors.New("invalid_exclusion")
		}
		first, second := normalizeEmail(parts[0]), normalizeEmail(parts[1])
		if first == "" || second == "" {
			return nil, errors.New("invalid_exclusion")
		}
		pairs = append(pairs, Pair{First: first, Second: second})
	}
	return pairs, nil
}

package keyextractor

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"strings"
)

type Strategy int

const (
	StrategyIP Strategy = iota
	StrategyAPIKey
	StrategyHeader
	StrategyComposite
)

type Extractor struct {
	strategy  Strategy
	headerKey string
}

func New(strategyName string, headerKey string) *Extractor {
	var strategy Strategy

	switch strategyName {
	case "api_key":
		strategy = StrategyAPIKey
	case "header":
		strategy = StrategyHeader
	case "composite":
		strategy = StrategyComposite
	default:
		strategy = StrategyIP
	}

	return &Extractor{
		strategy:  strategy,
		headerKey: headerKey,
	}
}

func (e *Extractor) Extract(r *http.Request) string {
	switch e.strategy {
	case StrategyIP:
		return e.extractIP(r)
	case StrategyAPIKey:
		return e.extractAPIKey(r)
	case StrategyHeader:
		return e.extractHeader(r)
	case StrategyComposite:
		return e.extractComposite(r)
	default:
		return e.extractIP(r)
	}
}

func (e *Extractor) extractIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.SplitN(xff, ",", 2)
		clientIP := strings.TrimSpace(parts[0])
		if parsedIP := net.ParseIP(clientIP); parsedIP != nil {
			return parsedIP.String()
		}
	}

	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		if parsedIP := net.ParseIP(xri); parsedIP != nil {
			return parsedIP.String()
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}

func (e *Extractor) extractAPIKey(r *http.Request) string {
	apiKey := r.Header.Get("X-API-Key")
	if apiKey == "" {
		apiKey = r.URL.Query().Get("api_key")
	}
	if apiKey == "" {
		return e.extractIP(r)
	}
	return fingerprint(apiKey)
}

func (e *Extractor) extractHeader(r *http.Request) string {
	value := r.Header.Get(e.headerKey)
	if value == "" {
		return e.extractIP(r)
	}
	return fingerprint(value)
}

func (e *Extractor) extractComposite(r *http.Request) string {
	ip := e.extractIP(r)
	composite := fmt.Sprintf("%s:%s:%s", r.Method, r.URL.Path, ip)
	return fingerprint(composite)
}

func fingerprint(input string) string {
	h := sha256.Sum256([]byte(input))
	return fmt.Sprintf("%x", h[:16])
}

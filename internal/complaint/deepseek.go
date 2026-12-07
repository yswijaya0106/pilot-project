package complaint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Parameter generasi yang di-pin (standar 1.4 A3; diverifikasi dengan panggilan nyata 2026-12-07: JSON mode +
// tanpa penalaran di deepseek-flash → JSON valid, tanpa reasoning_content).
const (
	DefaultAPIURL = "https://api.deepseek.com/chat/completions"
	Model         = "deepseek-flash"
	maxTokens     = 400
	callTimeout   = 20 * time.Second
	maxRespBytes  = 64 << 10

	// Harga per token (USD, tarif puncak = konservatif; dokumentasi DeepSeek 2026-12-04) untuk perkiraan biaya A7.
	// Ubah lewat PR bila harga berubah.
	priceInputPerToken  = 0.30 / 1e6
	priceOutputPerToken = 1.20 / 1e6
)

// ErrTransient menandai kegagalan sementara (429/5xx/timeout/jaringan/konten kosong/terpotong) → dijadwalkan ulang.
var ErrTransient = errors.New("kegagalan sementara penyedia")

// IsTransient melaporkan apakah err kegagalan sementara.
func IsTransient(err error) bool { return errors.Is(err, ErrTransient) }

// Usage adalah pemakaian token satu panggilan.
type Usage struct{ Input, Output, CacheHit int }

// CostUSD: perkiraan biaya dari tabel harga yang di-pin.
func (u Usage) CostUSD() float64 {
	return float64(u.Input)*priceInputPerToken + float64(u.Output)*priceOutputPerToken
}

// Completion adalah hasil satu panggilan model.
type Completion struct {
	Content      string
	FinishReason string
	Usage        Usage
	Latency      time.Duration
}

// Classifier memanggil model untuk satu teks yang sudah disamarkan.
type Classifier interface {
	Classify(ctx context.Context, masked string) (Completion, error)
}

// DeepSeek adalah klien Chat Completions DeepSeek. Redirect tidak pernah diikuti, sehingga header kunci tidak
// pernah terkirim ke host lain (TC-004-21).
type DeepSeek struct {
	url, key string
	http     *http.Client
}

// NewDeepSeek membuat klien; url kosong = DefaultAPIURL; timeout total per panggilan.
func NewDeepSeek(url, key string, timeout time.Duration) *DeepSeek {
	if url == "" {
		url = DefaultAPIURL
	}
	if timeout <= 0 {
		timeout = callTimeout
	}
	return &DeepSeek{url: url, key: key, http: &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		CacheHitTokens   int `json:"prompt_cache_hit_tokens"`
	} `json:"usage"`
}

// Classify memanggil model dengan JSON mode, tanpa penalaran, max_tokens 400, temperature 0.
func (d *DeepSeek) Classify(ctx context.Context, masked string) (Completion, error) {
	system, user := buildMessages(masked)
	payload, err := json.Marshal(map[string]any{
		"model":           Model,
		"messages":        []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}},
		"response_format": map[string]string{"type": "json_object"},
		"thinking":        map[string]string{"type": "disabled"},
		"max_tokens":      maxTokens,
		"temperature":     0,
		"stream":          false,
	})
	if err != nil {
		return Completion{}, fmt.Errorf("susun permintaan: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url, bytes.NewReader(payload))
	if err != nil {
		return Completion{}, fmt.Errorf("permintaan: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+d.key)
	req.Header.Set("Content-Type", "application/json")
	began := time.Now()
	resp, err := d.http.Do(req)
	if err != nil {
		return Completion{}, fmt.Errorf("%w: %v", ErrTransient, redactErr(err))
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRespBytes))
	if err != nil {
		return Completion{}, fmt.Errorf("%w: baca respons: %v", ErrTransient, err)
	}
	c := Completion{Latency: time.Since(began)}
	if resp.StatusCode != http.StatusOK {
		// 429/5xx sementara; 4xx lain (kunci salah, permintaan ditolak) juga dijadwalkan ulang lalu berakhir triase,
		// karena keluhan tidak boleh hilang; penyebabnya terlihat di log dan metrik.
		return c, fmt.Errorf("%w: HTTP %d", ErrTransient, resp.StatusCode)
	}
	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil || len(cr.Choices) == 0 {
		return c, fmt.Errorf("%w: respons bukan format chat", ErrTransient)
	}
	c.Content, c.FinishReason = cr.Choices[0].Message.Content, cr.Choices[0].FinishReason
	c.Usage = Usage{Input: cr.Usage.PromptTokens, Output: cr.Usage.CompletionTokens, CacheHit: cr.Usage.CacheHitTokens}
	if c.FinishReason == "length" {
		return c, fmt.Errorf("%w: keluaran terpotong (finish_reason=length)", ErrTransient)
	}
	return c, nil
}

// redactErr: error transport bisa memuat URL; kunci tidak pernah di URL, jadi cukup tipe + pesan pendek.
func redactErr(err error) string {
	var ue interface{ Timeout() bool }
	if errors.As(err, &ue) && ue.Timeout() {
		return "timeout"
	}
	return err.Error()
}

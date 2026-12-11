// Package envelope defines opaque authenticated ciphertext objects for Git storage.
package envelope

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
)

var (
	ErrInvalidSignature = errors.New("envelope: invalid signature")
	ErrEmptyPayload     = errors.New("envelope: empty ciphertext")
)

// Kind separates logic (prompts/skills) from session data.
type Kind string

const (
	KindLogic   Kind = "logic"
	KindSession Kind = "session"
	KindGrant   Kind = "grant"
)

// Envelope is what Git and the Runner may store — never plaintext.
type Envelope struct {
	ID         string `json:"id"`
	Kind       Kind   `json:"kind"`
	AgentID    string `json:"agent_id,omitempty"`
	Seq        uint64 `json:"seq"`
	ParentSeq  uint64 `json:"parent_seq"`
	Alg        string `json:"alg"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`  // base64
	Signature  string `json:"signature"`   // hex HMAC for v0 stub
	WriterRole string `json:"writer_role"` // state | bot | admin
}

// SignHMAC attaches a v0 authenticity tag. Real builds should use encrypt-then-sign
// with device keys; this keeps the contract testable without key infra.
func SignHMAC(e *Envelope, key []byte) error {
	if e == nil || e.Ciphertext == "" {
		return ErrEmptyPayload
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(fmt.Sprintf("%s|%s|%d|%s|%s", e.ID, e.Kind, e.Seq, e.Nonce, e.Ciphertext)))
	e.Signature = hex.EncodeToString(mac.Sum(nil))
	e.Alg = "hmac-sha256-v0"
	return nil
}

// VerifyHMAC checks the tag written by SignHMAC.
func VerifyHMAC(e Envelope, key []byte) error {
	if e.Ciphertext == "" {
		return ErrEmptyPayload
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(fmt.Sprintf("%s|%s|%d|%s|%s", e.ID, e.Kind, e.Seq, e.Nonce, e.Ciphertext)))
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(e.Signature)) {
		return ErrInvalidSignature
	}
	return nil
}

// EncodePlainForTest wraps plaintext as base64 ciphertext field (dev only).
func EncodePlainForTest(plain []byte) string {
	return base64.StdEncoding.EncodeToString(plain)
}

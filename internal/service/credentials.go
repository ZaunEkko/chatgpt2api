package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func (s *AuthService) WebSession(id Identity, expires int64) string {
	deadline := strconv.FormatInt(expires, 10)
	mac := hmac.New(sha256.New, []byte(s.adminKey))
	fmt.Fprintf(mac, "studio/v1/%s\n%s\n%s\n%d", deadline, id.ID, id.keyHash, id.epoch)
	return id.ID + "." + deadline + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *AuthService) SessionIdentity(ctx context.Context, token string) (Identity, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Identity{}, ErrUnauthorized
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || exp <= time.Now().Unix() {
		return Identity{}, ErrUnauthorized
	}
	id := Identity{ID: "admin", Role: "admin"}
	if parts[0] != "admin" {
		item, err := s.repo.APIKeyByID(ctx, parts[0])
		if err != nil || !item.Enabled || item.Role != "user" {
			return Identity{}, ErrUnauthorized
		}
		id = KeyIdentity(item)
	}
	if !hmac.Equal([]byte(token), []byte(s.WebSession(id, exp))) {
		return Identity{}, ErrUnauthorized
	}
	return id, nil
}

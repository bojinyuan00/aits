package accesskey

import (
	"crypto/rand"
	"crypto/sha256"
	"strings"
)

const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

func random(n int) string {
	// 只接受 62 的整数倍个候选值，避免取模偏差。
	out := make([]byte, 0, n)
	for len(out) < n {
		var buf [64]byte
		rand.Read(buf[:])
		for _, b := range buf {
			if b < 248 {
				out = append(out, alphabet[int(b)%len(alphabet)])
				if len(out) == n {
					break
				}
			}
		}
	}
	return string(out)
}

func Issue() (string, string, []byte) {
	prefix := "aits_" + random(8)
	key := prefix + "_" + random(43)
	return key, prefix, digest(key)
}

func digest(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

func Authorization(headers []string) []byte {
	if len(headers) != 1 {
		return nil
	}
	scheme, key, ok := strings.Cut(headers[0], " ")
	key = strings.TrimLeft(key, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || len(key) != 57 || !strings.HasPrefix(key, "aits_") || key[13] != '_' {
		return nil
	}
	for _, c := range key[5:13] + key[14:] {
		if !strings.ContainsRune(alphabet, c) {
			return nil
		}
	}
	return digest(key)
}

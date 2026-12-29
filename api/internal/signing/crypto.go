// Package signing adalah tanda tangan elektronik: authenticator, catatan
// tanda tangan yang tidak bisa diubah, dan halaman verifikasi. Gambar tanda
// tangan sengaja tidak pernah disimpan.
package signing

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

const totpPeriod = 30

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// totpAt menghitung kode 6 digit (RFC 6238, HMAC-SHA1) untuk satu langkah waktu.
func totpAt(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", code%1000000)
}

// matchTOTP mengembalikan langkah waktu yang cocok (toleransi satu langkah) dan
// lebih baru dari lastStep, sehingga satu kode tidak bisa dipakai dua kali.
func matchTOTP(secret []byte, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	current := now.Unix() / totpPeriod
	for step := current - 1; step <= current+1; step++ {
		if step > lastStep && subtle.ConstantTimeCompare([]byte(totpAt(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// subKey memisahkan kunci enkripsi dan kunci MAC dari SIGNING_KEY.
func subKey(master []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}

func gcm(master []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(subKey(master, "totp-secret"))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal mengenkripsi; aad mengikat hasilnya ke satu pengguna.
func seal(master, plain []byte, aad string) ([]byte, error) {
	g, err := gcm(master)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, plain, []byte(aad)), nil
}

func open(master, sealed []byte, aad string) ([]byte, error) {
	g, err := gcm(master)
	if err != nil {
		return nil, err
	}
	if len(sealed) < g.NonceSize() {
		return nil, errors.New("data terenkripsi rusak")
	}
	return g.Open(nil, sealed[:g.NonceSize()], sealed[g.NonceSize():], []byte(aad))
}

// recordMAC mengunci isi satu catatan tanda tangan.
func recordMAC(master []byte, parts ...string) string {
	mac := hmac.New(sha256.New, subKey(master, "signature-record"))
	for _, p := range parts {
		fmt.Fprintf(mac, "%d:%s", len(p), p)
	}
	return hex.EncodeToString(mac.Sum(nil))
}

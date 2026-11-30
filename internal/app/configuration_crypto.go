package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/scrypt"
	"io"
)

type encryptedConfiguration struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	KDF     string `json:"kdf"`
	Salt    string `json:"salt"`
	Nonce   string `json:"nonce"`
	Data    string `json:"data"`
}

const configurationAAD = "infrahealth-configuration-encrypted:v1"

func configurationCipher(password string, salt []byte) (cipher.AEAD, error) {
	key, err := scrypt.Key([]byte(password), salt, 32768, 8, 1, 32)
	if err != nil {
		return nil, err
	}
	defer func() {
		for i := range key {
			key[i] = 0
		}
	}()
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
func encryptConfiguration(data []byte, password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	aead, err := configurationCipher(password, salt)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	wrapper := encryptedConfiguration{Format: "infrahealth-configuration-encrypted", Version: 1, KDF: "scrypt-32768-8-1", Salt: base64.StdEncoding.EncodeToString(salt), Nonce: base64.StdEncoding.EncodeToString(nonce), Data: base64.StdEncoding.EncodeToString(aead.Seal(nil, nonce, data, []byte(configurationAAD)))}
	encoded, err := json.MarshalIndent(wrapper, "", "  ")
	if len(encoded) > ConfigurationFileLimit {
		return "", errors.New("configuration exceeds file size limit")
	}
	return string(encoded), err
}
func decryptConfiguration(content, password string) ([]byte, error) {
	invalid := errors.New("configuration password is incorrect or file is damaged")
	if len(content) > ConfigurationFileLimit || len(password) == 0 || len(password) > 1024 {
		return nil, invalid
	}
	var wrapper encryptedConfiguration
	decoder := json.NewDecoder(bytes.NewBufferString(content))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&wrapper) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, invalid
	}
	if wrapper.Format != "infrahealth-configuration-encrypted" || wrapper.Version != 1 || wrapper.KDF != "scrypt-32768-8-1" {
		return nil, invalid
	}
	salt, e := base64.StdEncoding.DecodeString(wrapper.Salt)
	if e != nil || len(salt) != 16 {
		return nil, invalid
	}
	nonce, e := base64.StdEncoding.DecodeString(wrapper.Nonce)
	if e != nil || len(nonce) != 12 {
		return nil, invalid
	}
	data, e := base64.StdEncoding.DecodeString(wrapper.Data)
	if e != nil {
		return nil, invalid
	}
	aead, e := configurationCipher(password, salt)
	if e != nil {
		return nil, invalid
	}
	plain, e := aead.Open(nil, nonce, data, []byte(configurationAAD))
	if e != nil {
		return nil, invalid
	}
	return plain, nil
}

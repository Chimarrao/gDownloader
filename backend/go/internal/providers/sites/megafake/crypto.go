package megafake

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/json"
	"math/rand"
	"strings"
)

func randomBytes(rng *rand.Rand, n int) []byte {
	out := make([]byte, n)
	rng.Read(out)
	return out
}

func b64(data []byte) string {
	return strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimRight(base64Std(data), "="))
}

// ecb cifra cada bloco de 16 bytes sozinho (como o Mega faz com as chaves dos nós).
func ecb(key, plain []byte) []byte {
	block, _ := aes.NewCipher(key)
	out := make([]byte, len(plain))
	for i := 0; i < len(plain); i += 16 {
		block.Encrypt(out[i:i+16], plain[i:i+16])
	}
	return out
}

// encryptAttr monta o atributo cifrado: MEGA{"n":"nome"} com zeros até múltiplo de 16, em CBC com IV zero.
func encryptAttr(key []byte, name string) string {
	payload, _ := json.Marshal(map[string]string{"n": name})
	plain := append([]byte("MEGA"), payload...)
	for len(plain)%16 != 0 {
		plain = append(plain, 0)
	}
	block, _ := aes.NewCipher(key[:16])
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(out, plain)
	return b64(out)
}

// ctr cifra o conteúdo em AES-CTR com nonce de 8 bytes e contador de 64 bits começando em zero.
func ctr(aesKey, nonce, plain []byte) []byte {
	block, _ := aes.NewCipher(aesKey)
	iv := make([]byte, 16)
	copy(iv, nonce)
	binary.BigEndian.PutUint64(iv[8:], 0)
	out := make([]byte, len(plain))
	cipher.NewCTR(block, iv).XORKeyStream(out, plain)
	return out
}

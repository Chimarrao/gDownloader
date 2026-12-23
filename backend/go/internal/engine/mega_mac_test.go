package engine

import (
	"crypto/aes"
	"encoding/binary"
	"io"
	"os"
)

// megaMetaMAC calcula o "meta-MAC" de 8 bytes que o Mega grava dentro da chave do arquivo
// (bytes 24 a 31). É a prova de que o arquivo foi decifrado certo: se qualquer byte do conteúdo
// estiver errado, o valor muda. O arquivo é lido em pedaços (os blocos de MAC crescem de 128 KiB
// até 1 MiB), então cabe em qualquer tamanho.
func megaMetaMAC(path string, key []byte) ([8]byte, error) {
	var meta [8]byte
	file, err := os.Open(path)
	if err != nil {
		return meta, err
	}
	defer file.Close()
	aesKey := make([]byte, 16)
	for i := range aesKey {
		aesKey[i] = key[i] ^ key[i+16]
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return meta, err
	}
	var fileMAC [16]byte
	for chunk := 0; ; chunk++ {
		size := (chunk + 1) * 128 * 1024
		if size > 1024*1024 {
			size = 1024 * 1024
		}
		buf := make([]byte, size)
		n, readErr := io.ReadFull(file, buf)
		if n > 0 {
			chunkMAC := megaChunkMAC(block, key[16:24], buf[:n])
			for i := range fileMAC {
				fileMAC[i] ^= chunkMAC[i]
			}
			block.Encrypt(fileMAC[:], fileMAC[:])
		}
		if readErr != nil {
			break
		}
	}
	w := [4]uint32{
		binary.BigEndian.Uint32(fileMAC[0:4]), binary.BigEndian.Uint32(fileMAC[4:8]),
		binary.BigEndian.Uint32(fileMAC[8:12]), binary.BigEndian.Uint32(fileMAC[12:16]),
	}
	binary.BigEndian.PutUint32(meta[0:4], w[0]^w[1])
	binary.BigEndian.PutUint32(meta[4:8], w[2]^w[3])
	return meta, nil
}

// megaChunkMAC faz o CBC-MAC de um pedaço: começa com o nonce repetido duas vezes (SEM cifrar esse
// valor inicial) e, para cada bloco de 16 bytes (o último completado com zeros), faz XOR com o
// acumulado e cifra. Conferido contra um arquivo real do Mega: o resultado bate com o meta-MAC da chave.
func megaChunkMAC(block interface{ Encrypt(dst, src []byte) }, nonce, data []byte) [16]byte {
	var mac [16]byte
	copy(mac[0:8], nonce)
	copy(mac[8:16], nonce)
	for offset := 0; offset < len(data); offset += 16 {
		var piece [16]byte
		copy(piece[:], data[offset:])
		for i := range mac {
			mac[i] ^= piece[i]
		}
		block.Encrypt(mac[:], mac[:])
	}
	return mac
}

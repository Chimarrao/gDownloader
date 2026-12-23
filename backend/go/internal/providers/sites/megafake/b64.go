package megafake

import "encoding/base64"

// base64Std é o base64 padrão (com "="); b64 troca o alfabeto e tira o "=" como o Mega faz.
func base64Std(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}

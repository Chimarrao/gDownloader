// Comando contract compara respostas HTTP com golden files gravados do Rust.
// É o juiz da migração: o mesmo pedido tem que devolver o mesmo JSON no Go,
// ignorando só o que muda entre execuções (ids, horários, caminhos da máquina).
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// volatile são campos que o Rust preenche com hora, porta ou caminho local.
var volatile = map[string]bool{
	"id": true, "created_at": true, "createdAt": true, "updated_at": true,
	"updatedAt": true, "timestamp": true, "cached_at": true, "cachedAt": true,
	"last_checked_at": true, "lastCheckedAt": true, "last_used_at": true,
	"lastUsedAt": true, "port": true, "dbPath": true, "outputDir": true,
	"output_dir": true, "version": true, "applied_at": true, "appliedAt": true,
	"caCertPath": true,
	// "ticks" é o anel de velocidade por segundo: o Rust grava um tick assim
	// que sobe e o Go só grava no primeiro segundo, então o conteúdo depende
	// de há quantos segundos o backend subiu. O formato do objeto continua
	// conferido pelo golden; só a lista em si é volátil.
	"ticks": true,
}

// Normalize tira campos voláteis e ordena objetos para a comparação ser estável.
func Normalize(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, child := range typed {
			if volatile[key] {
				continue
			}
			out[key] = Normalize(child)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, child := range typed {
			out[i] = Normalize(child)
		}
		return out
	default:
		return value
	}
}

// Canonical devolve JSON estável (chaves ordenadas) já normalizado.
func Canonical(raw []byte) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return []byte("null"), nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		// Resposta que não é JSON (jdcheck.js, por exemplo) compara o texto cru.
		return raw, nil
	}
	return json.Marshal(Normalize(value))
}

// Equal diz se dois corpos batem depois da normalização.
func Equal(got, want []byte) (bool, string) {
	left, errLeft := Canonical(got)
	right, errRight := Canonical(want)
	if errLeft != nil || errRight != nil {
		return false, fmt.Sprintf("canonical: %v %v", errLeft, errRight)
	}
	if bytes.Equal(left, right) {
		return true, ""
	}
	return false, fmt.Sprintf("got %s\nwant %s", left, right)
}

// LoadGolden lê testdata/<name>.json.
func LoadGolden(dir, name string) ([]byte, error) {
	return os.ReadFile(filepath.Join(dir, name+".json"))
}

// Names lista os golden files sem extensão, em ordem.
func Names(dir string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(matches))
	for _, match := range matches {
		base := filepath.Base(match)
		names = append(names, base[:len(base)-len(".json")])
	}
	sort.Strings(names)
	return names, nil
}

// WriteGolden grava o corpo já em JSON canônico. Usado só ao regravar do Rust.
func WriteGolden(dir, name string, body []byte) error {
	canonical, err := Canonical(body)
	if err != nil {
		return err
	}
	var pretty any
	if err := json.Unmarshal(canonical, &pretty); err != nil {
		return os.WriteFile(filepath.Join(dir, name+".json"), canonical, 0o644)
	}
	encoded, err := json.MarshalIndent(pretty, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	return os.WriteFile(filepath.Join(dir, name+".json"), encoded, 0o644)
}

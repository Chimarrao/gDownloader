// Package models reúne as estruturas de dados que trafegam em JSON entre a
// interface e os backends (configurações, downloads, histórico, pacotes,
// eventos etc.). As tags `json:"..."` são o contrato com o Vue e com o Rust:
// não renomeie campo sem conferir os dois lados.
//
// Arquivos: download.go (estados, hash esperado, Download, rota de rede e
// filhos de pasta); settings.go (configuração pública, credenciais e acesso
// remoto); records.go (histórico, pacotes, cache, eventos, senhas de arquivo
// e itens do interceptador).
package models

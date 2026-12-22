package engine

import "errors"

// Os textos batem com o download do Rust. Seleção que não acha ninguém não
// usa a frase de pasta vazia.
var errDriveSelection = errors.New("Itens selecionados não encontrados na pasta do Google Drive")
var errDriveEmpty = errors.New("Pasta do Google Drive vazia ou sem arquivos acessíveis")

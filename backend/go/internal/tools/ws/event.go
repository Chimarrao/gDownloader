package ws

// ProgressEvent é o tick de progresso enviado no WebSocket.
// O campo package_id segue o Rust (snake_case). Ponteiro nil omite a chave
// de propósito: evento sem pacote não pode apagar o grupo que a UI já tem.
// Quando o banco tem o id, a string vai no JSON e a lista reagrupa na hora.
type ProgressEvent struct {
	Type      string  `json:"type"`
	ID        string  `json:"id"`
	Bytes     uint64  `json:"bytes"`
	Total     uint64  `json:"total"`
	Speed     uint64  `json:"speed"`
	Eta       uint64  `json:"eta"`
	Status    string  `json:"status"`
	PackageID *string `json:"package_id,omitempty"`
}

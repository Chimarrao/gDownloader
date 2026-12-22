package engine

import "encoding/json"

// Event é uma mensagem no formato do enum WsEvent do Rust
// (serde tag = "type", snake_case). A interface ainda escuta o processo
// Rust; este JSON só passa a valer quando a fila for trocada.
type Event struct {
	body any
}

// MarshalJSON grava o corpo com os campos que o preload já lê.
func (e Event) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.body)
}

// progressBody inclui os child_* nulos de propósito. O Serde do Rust manda
// null, e omitir package_id (ponteiro nil) evita a UI apagar o grupo.
type progressBody struct {
	Type          string  `json:"type"`
	ID            string  `json:"id"`
	Bytes         uint64  `json:"bytes"`
	Total         uint64  `json:"total"`
	Speed         uint64  `json:"speed"`
	Eta           uint64  `json:"eta"`
	Status        string  `json:"status"`
	ChildPath     *string `json:"child_path"`
	ChildFilename *string `json:"child_filename"`
	ChildBytes    *uint64 `json:"child_bytes"`
	ChildTotal    *uint64 `json:"child_total"`
	ChildSpeed    *uint64 `json:"child_speed"`
	ChildEta      *uint64 `json:"child_eta"`
	PackageID     *string `json:"package_id,omitempty"`
}

type statusBody struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Status string `json:"status"`
}

// statusChangedBody deixa error, retry_at e captcha como null quando vazios,
// igual ao variant StatusChanged do Rust, que não usa skip_serializing_if.
type statusChangedBody struct {
	Type           string  `json:"type"`
	ID             string  `json:"id"`
	Status         string  `json:"status"`
	Error          *string `json:"error"`
	RetryAt        *uint64 `json:"retry_at"`
	CaptchaType    *string `json:"captcha_type"`
	CaptchaSiteKey *string `json:"captcha_sitekey"`
	CaptchaPageURL *string `json:"captcha_page_url"`
}

type completeBody struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Path string `json:"path"`
}

type errorBody struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Message string `json:"message"`
}

func newProgress(id string, bytes, total, speed, eta uint64, status string, packageID *string) Event {
	return Event{body: progressBody{
		Type: "progress", ID: id, Bytes: bytes, Total: total,
		Speed: speed, Eta: eta, Status: status, PackageID: packageID,
	}}
}

// newFolderProgress é o progress de um arquivo dentro da pasta. childPath nil
// deixa child_path null, como o Rust manda na lista do PixelDrain (a interface
// casa pelo nome). A pasta do MediaFire manda o caminho relativo: dois arquivos
// podem ter o mesmo nome em subpastas diferentes.
func newFolderProgress(id string, bytes, total, speed, eta uint64, status string, packageID *string, childName string, childPath *string, childBytes, childTotal, childSpeed, childEta uint64) Event {
	name := childName
	got, childSize, childRate, childLeft := childBytes, childTotal, childSpeed, childEta
	return Event{body: progressBody{
		Type: "progress", ID: id, Bytes: bytes, Total: total,
		Speed: speed, Eta: eta, Status: status, PackageID: packageID,
		ChildPath: childPath, ChildFilename: &name, ChildBytes: &got, ChildTotal: &childSize,
		ChildSpeed: &childRate, ChildEta: &childLeft,
	}}
}

func newStatus(id, status string) Event {
	return Event{body: statusBody{Type: "status", ID: id, Status: status}}
}

func newStatusChanged(id, status string, message *string, retryAt *uint64) Event {
	return Event{body: statusChangedBody{
		Type: "status_changed", ID: id, Status: status, Error: message, RetryAt: retryAt,
	}}
}

func newComplete(id, path string) Event {
	return Event{body: completeBody{Type: "complete", ID: id, Path: path}}
}

func newError(id, message string) Event {
	return Event{body: errorBody{Type: "error", ID: id, Message: message}}
}

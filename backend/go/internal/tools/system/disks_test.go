package system

import "testing"

func TestIsInternalDevice(t *testing.T) {
	if !isInternalDevice(t.TempDir()) {
		t.Fatal("a pasta temporária fica no disco interno")
	}
	if !isInternalDevice("/") {
		t.Fatal("a raiz é o disco do sistema")
	}
	if isInternalDevice("/caminho/que/nao/existe") {
		t.Fatal("caminho inexistente não deve contar como interno")
	}
}

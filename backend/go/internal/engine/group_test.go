package engine

import (
	"context"
	"testing"
)

func TestChaveDeGrupoIgnoraFragmentoDaPasta(t *testing.T) {
	a := sourceGroupKey("Mega", "https://mega.nz/folder/bGAXWLaB#svA6IqCjC_SWjQbnDn8hlA")
	b := sourceGroupKey("Mega", "https://mega.nz/folder/bGAXWLaB#svA6IqCjC_SWjQbnDn8hlA ")
	c := sourceGroupKey("Mega", "https://mega.nz/folder/bGAXWLaB#outraChaveDeDecriptacao")
	if a != b || a != c {
		t.Fatalf("mesma pasta: %s %s %s", a, b, c)
	}
	if a == sourceGroupKey("Mega", "https://mega.nz/folder/OUTRAPASTA#x") {
		t.Fatal("pastas diferentes casaram")
	}
	if a == sourceGroupKey("MediaFire", "https://mega.nz/folder/bGAXWLaB#x") {
		t.Fatal("providers diferentes casaram")
	}
}

func TestPartesDeArquivoCompartilhamBase(t *testing.T) {
	names := []string{
		"Sooros198180BuaRmxAVFAC0RLiaKo.part1.rar",
		"Sooros198180BuaRmxAVFAC0RLiaKo.part2.rar",
		"Sooros198180BuaRmxAVFAC0RLiaKo.part7.rar",
	}
	base := archivePartBase(names[0])
	if base == "" || base != archivePartBase(names[1]) || base != archivePartBase(names[2]) {
		t.Fatalf("base: %s", base)
	}
	if archivePartBase("filme.mkv") != "" {
		t.Fatal("arquivo comum não devia agrupar")
	}
	if archivePartBase("Backup.rar") != archivePartBase("Backup.r00") {
		t.Fatal("rar legado")
	}
	keysA := groupKeys("Rapidgator", "https://rapidgator.net/file/aaa/a.part1.rar", names[0])
	keysB := groupKeys("Rapidgator", "https://rapidgator.net/file/bbb/a.part2.rar", names[1])
	if !sharesGroup(keysA, keysB) {
		t.Fatal("partes com URL diferente não agruparam")
	}
}

func TestDoisDownloadsDaMesmaPastaEntramNoPacote(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.seed(Item{
		ID: "m1", Provider: "Mega", Filename: "foto.bin",
		URL: "https://mega.nz/folder/bGAXWLaB#chave1", Status: "paused",
		DestPath: t.TempDir() + "/foto.bin",
	})
	service.seed(Item{
		ID: "m2", Provider: "Mega", Filename: "video.bin",
		URL: "https://mega.nz/folder/bGAXWLaB#chave2", Status: "paused",
		DestPath: t.TempDir() + "/video.bin",
	})
	service.groupNew("m2")
	first := mustItem(t, service, "m1")
	second := mustItem(t, service, "m2")
	if first.PackageID == nil || second.PackageID == nil || *first.PackageID != *second.PackageID {
		t.Fatalf("pacotes: %v %v", first.PackageID, second.PackageID)
	}
	var name string
	if err := service.db.QueryRow(`SELECT name FROM packages WHERE id = ?`, *first.PackageID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "video.bin" {
		t.Fatalf("nome do pacote: %s", name)
	}
}

// As rotas /packages gravam só no banco; o motor precisa espelhar o pacote na memória, senão
// GET /downloads mostra o item sem grupo até reiniciar o app.
func TestSyncPackageEReleasePackageAtualizamAMemoria(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.PauseAll()
	name := "ep.bin"
	item, err := service.Add(context.Background(), AddRequest{URL: "http://127.0.0.1:1/ep.bin", DestDir: t.TempDir(), Filename: &name})
	if err != nil {
		t.Fatal(err)
	}
	service.SyncPackage(item.ID, "pkg-1")
	if got := listed(service, item.ID); got == nil || got.PackageID == nil || *got.PackageID != "pkg-1" {
		t.Fatalf("pacote não foi espelhado: %+v", got)
	}
	service.ReleasePackage("pkg-1")
	if got := listed(service, item.ID); got == nil || got.PackageID != nil {
		t.Fatalf("pacote deveria ter sido solto: %+v", got)
	}
	service.SyncPackage(item.ID, "pkg-2")
	service.SyncPackage(item.ID, "")
	if got := listed(service, item.ID); got == nil || got.PackageID != nil {
		t.Fatalf("pacote vazio deveria soltar: %+v", got)
	}
}

// listed devolve o item como GET /downloads o mostraria (a lista em memória do motor).
func listed(service *Service, id string) *Item {
	for _, item := range service.List() {
		if item.ID == id {
			copy := item
			return &copy
		}
	}
	return nil
}

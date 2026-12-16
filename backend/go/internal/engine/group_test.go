package engine

import "testing"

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

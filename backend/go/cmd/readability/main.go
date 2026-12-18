// Comando readability mede o quanto o código Go deste projeto é fácil de ler.
//
// Ele aplica, de forma automática, as regras de legibilidade que o projeto
// adotou (baseadas no guia de boas práticas de Go do Google, mais a exigência
// de "comentar bastante"). Serve de placar: o objetivo é chegar a zero
// violações, e o comando termina com erro enquanto houver alguma, se for
// chamado com -fail.
//
// Uso (de dentro de backend/go):
//
//	go run ./cmd/readability                 # resumo por regra e por pacote
//	go run ./cmd/readability -detail 40      # mostra até 40 ocorrências por regra
//	go run ./cmd/readability -fail           # sai com código 1 se houver violação
//	go run ./cmd/readability -rule R2        # só uma regra
//	go run ./cmd/readability ./internal/engine   # só uma pasta
//
// As regras estão descritas em ruleDescriptions logo abaixo.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Limites que definem "curto o bastante para ler de uma vez".
const (
	maxFileLines     = 300 // linhas por arquivo (sem contar testes)
	maxFunctionLines = 50  // linhas por função ou método
	// minLinesNeedingDoc é o tamanho a partir do qual até uma função não
	// exportada precisa de comentário acima dela.
	minLinesNeedingDoc = 8
	// minInformativeWords é quantas palavras de um comentário precisam ser
	// "novas" (não estar no nome da função nem ser palavra de ligação) para ele
	// contar como explicação. "WriteHeader escreve header" não passa.
	minInformativeWords = 3
	// templateRepeatLimit: o mesmo texto de comentário (trocando só o nome) em
	// tantas funções ou mais é fórmula pronta, não explicação.
	templateRepeatLimit = 4
)

// fillerPatterns são frases de enchimento já vistas no projeto: servem só para
// apontar o problema com clareza; a regra geral (palavras novas e repetição)
// pega variações delas.
var fillerPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)conforme o contrato de`),
	regexp.MustCompile(`(?i)implementa \S+ no pacote`),
	regexp.MustCompile(`\(\d+ linhas\)`),
}

// stopWords são palavras de ligação que não explicam nada sozinhas.
var stopWords = map[string]bool{
	"o": true, "a": true, "os": true, "as": true, "um": true, "uma": true, "de": true,
	"do": true, "da": true, "dos": true, "das": true, "e": true, "ou": true, "que": true,
	"para": true, "no": true, "na": true, "nos": true, "nas": true, "em": true,
	"com": true, "por": true, "se": true, "ao": true, "à": true, "é": true, "são": true,
}

// fileLengthExemptions lista arquivos que o dono do projeto decidiu manter
// grandes por enquanto. O valor é o motivo, para ninguém apagar a isenção sem
// saber por que ela existe. Só vale para R5 (tamanho do arquivo); as funções
// dentro dele continuam sujeitas a R4.
var fileLengthExemptions = map[string]string{
	"internal/index.go": "toda a porta de entrada (front) num arquivo só, por decisão do dono; dividir depois",
}

// ruleDescriptions é a lista de regras, na ordem em que aparecem no relatório.
var ruleDescriptions = []struct{ id, text string }{
	{"R1", "pacote sem comentário de pacote (// Package nome ...)"},
	{"R2", "identificador exportado (função, método, tipo, const, var) sem comentário"},
	{"R3", "função não exportada com 8+ linhas e sem comentário acima"},
	{"R4", "função ou método com mais de 50 linhas"},
	{"R5", "arquivo (sem ser teste) com mais de 300 linhas"},
	{"R6", "panic fora do pacote main"},
	{"R7", "log.Fatal ou os.Exit fora do pacote main"},
	{"R8", "pacote com nome vago (util, utils, common, misc)"},
	{"R9", "função com prefixo Get (o guia pede nome de substantivo: JobName, não GetJobName)"},
	{"R10", "comentário de enchimento: repete o nome, usa fórmula pronta ou não acrescenta informação"},
}

// docRecord guarda um comentário de função já normalizado, para a regra R10
// comparar o texto entre funções diferentes.
type docRecord struct {
	file       string
	line       int
	name       string
	normalized string
}

// collectedDocs acumula os comentários de todas as funções examinadas.
var collectedDocs []docRecord

// flaggedDocs marca (arquivo:linha) as funções que já foram acusadas de
// enchimento por conteúdo, para a checagem de repetição não contar duas vezes.
var flaggedDocs = map[string]bool{}

// violation é uma regra quebrada em um lugar do código.
type violation struct {
	rule string
	file string
	line int
	what string
}

func main() {
	detail := flag.Int("detail", 15, "quantas ocorrências mostrar por regra")
	failOnViolation := flag.Bool("fail", false, "sai com código 1 se houver violação")
	onlyRule := flag.String("rule", "", "mostra só esta regra (ex.: R2)")
	flag.Parse()

	roots := flag.Args()
	if len(roots) == 0 {
		roots = []string{"."}
	}

	var found []violation
	for _, root := range roots {
		found = append(found, scanTree(root)...)
	}
	found = append(found, findTemplateComments()...)
	if *onlyRule != "" {
		found = keepRule(found, *onlyRule)
	}

	printReport(found, *detail)
	if *failOnViolation && len(found) > 0 {
		os.Exit(1)
	}
}

// keepRule devolve só as violações da regra pedida.
func keepRule(all []violation, rule string) []violation {
	var kept []violation
	for _, item := range all {
		if item.rule == rule {
			kept = append(kept, item)
		}
	}
	return kept
}

// scanTree percorre uma pasta e examina cada pasta que tenha arquivos .go.
func scanTree(root string) []violation {
	var found []violation
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if name == "vendor" || name == "testdata" || name == ".git" {
			return filepath.SkipDir
		}
		found = append(found, scanPackageDir(path)...)
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "percorrer %s: %v\n", root, err)
	}
	return found
}

// scanPackageDir examina os arquivos .go (sem testes) de UMA pasta.
func scanPackageDir(dir string) []violation {
	fset := token.NewFileSet()
	files, err := parseDir(fset, dir)
	if err != nil || len(files) == 0 {
		return nil
	}

	var found []violation
	found = append(found, checkPackageLevel(fset, dir, files)...)
	for path, file := range files {
		found = append(found, checkFileLevel(fset, path, file)...)
	}
	return found
}

// parseDir lê os arquivos .go de uma pasta, ignorando testes e código gerado.
func parseDir(fset *token.FileSet, dir string) (map[string]*ast.File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("ler pasta %s: %w", dir, err)
	}
	files := map[string]*ast.File{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ler %s: %v\n", path, err)
			continue
		}
		if isGenerated(file) {
			continue
		}
		files[path] = file
	}
	return files, nil
}

// isGenerated reconhece o cabeçalho padrão "Code generated ... DO NOT EDIT".
func isGenerated(file *ast.File) bool {
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if strings.Contains(comment.Text, "Code generated") && strings.Contains(comment.Text, "DO NOT EDIT") {
				return true
			}
		}
	}
	return false
}

// checkPackageLevel aplica as regras que valem para o pacote inteiro (R1, R8).
func checkPackageLevel(fset *token.FileSet, dir string, files map[string]*ast.File) []violation {
	var found []violation
	var anyFile string
	hasPackageDoc := false
	packageName := ""
	for path, file := range files {
		anyFile = path
		packageName = file.Name.Name
		if file.Doc != nil && len(file.Doc.List) > 0 {
			hasPackageDoc = true
		}
	}
	if !hasPackageDoc {
		found = append(found, violation{"R1", anyFile, 1, "pacote " + packageName})
	}
	switch strings.ToLower(filepath.Base(dir)) {
	case "util", "utils", "common", "misc":
		found = append(found, violation{"R8", anyFile, 1, "pasta " + filepath.Base(dir)})
	}
	return found
}

// checkFileLevel aplica as regras de um arquivo: tamanho, comentários,
// tamanho das funções e chamadas proibidas fora do main.
func checkFileLevel(fset *token.FileSet, path string, file *ast.File) []violation {
	var found []violation
	isMain := file.Name.Name == "main"

	lines := fset.Position(file.End()).Line
	if lines > maxFileLines && !isLengthExempt(path) {
		found = append(found, violation{"R5", path, 1, fmt.Sprintf("%d linhas", lines)})
	}

	for _, decl := range file.Decls {
		switch typed := decl.(type) {
		case *ast.FuncDecl:
			found = append(found, checkFunction(fset, path, typed)...)
		case *ast.GenDecl:
			found = append(found, checkDeclaration(fset, path, typed)...)
		}
	}
	if !isMain {
		found = append(found, checkForbiddenCalls(fset, path, file)...)
	}
	return found
}

// isLengthExempt diz se o arquivo tem isenção de tamanho (ver fileLengthExemptions).
func isLengthExempt(path string) bool {
	normalized := filepath.ToSlash(path)
	for suffix := range fileLengthExemptions {
		if normalized == suffix || strings.HasSuffix(normalized, "/"+suffix) {
			return true
		}
	}
	return false
}

// checkFunction examina uma função ou método: comentário, tamanho e nome.
func checkFunction(fset *token.FileSet, path string, fn *ast.FuncDecl) []violation {
	var found []violation
	line := fset.Position(fn.Pos()).Line
	size := fset.Position(fn.End()).Line - line + 1
	name := fn.Name.Name
	hasDoc := fn.Doc != nil && len(fn.Doc.List) > 0

	if fn.Name.IsExported() && !hasDoc {
		found = append(found, violation{"R2", path, line, name})
	}
	if !fn.Name.IsExported() && !hasDoc && size >= minLinesNeedingDoc {
		found = append(found, violation{"R3", path, line, fmt.Sprintf("%s (%d linhas)", name, size)})
	}
	if size > maxFunctionLines {
		found = append(found, violation{"R4", path, line, fmt.Sprintf("%s (%d linhas)", name, size)})
	}
	if hasGetPrefix(name) {
		found = append(found, violation{"R9", path, line, name})
	}
	if hasDoc {
		text := fn.Doc.Text()
		collectedDocs = append(collectedDocs, docRecord{path, line, name, normalizeDoc(text, name)})
		if why := fillerReason(text, name); why != "" {
			flaggedDocs[fmt.Sprintf("%s:%d", path, line)] = true
			found = append(found, violation{"R10", path, line, name + ": " + why})
		}
	}
	return found
}

// fillerReason devolve o motivo de um comentário ser enchimento, ou "" se ele
// parece uma explicação de verdade. Duas checagens: frases de fórmula pronta
// e quantidade de palavras que realmente dizem algo além do nome da função.
func fillerReason(doc, name string) string {
	for _, pattern := range fillerPatterns {
		if pattern.MatchString(doc) {
			return "fórmula pronta (" + pattern.String() + ")"
		}
	}
	if informativeWords(doc, name) < minInformativeWords {
		return fmt.Sprintf("menos de %d palavras além do nome", minInformativeWords)
	}
	return ""
}

// informativeWords conta as palavras do comentário que não são o nome da
// função, nem partes dele (WriteHeader → write, header), nem palavra de ligação.
func informativeWords(doc, name string) int {
	nameWords := map[string]bool{}
	for _, word := range splitIdentifier(name) {
		nameWords[word] = true
	}
	seen := map[string]bool{}
	for _, word := range wordsOf(doc) {
		if stopWords[word] || nameWords[word] || seen[word] {
			continue
		}
		seen[word] = true
	}
	return len(seen)
}

// splitIdentifier quebra CamelCase em palavras minúsculas: "WriteHeader" → write, header.
func splitIdentifier(name string) []string {
	var words []string
	var current []rune
	for _, r := range name {
		if unicode.IsUpper(r) && len(current) > 0 {
			words = append(words, strings.ToLower(string(current)))
			current = nil
		}
		current = append(current, r)
	}
	if len(current) > 0 {
		words = append(words, strings.ToLower(string(current)))
	}
	return words
}

// wordsOf separa um texto em palavras minúsculas (só letras e dígitos).
func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// normalizeDoc troca o nome da função por X e tira números, para dois
// comentários feitos pela mesma fórmula ficarem idênticos.
func normalizeDoc(doc, name string) string {
	text := strings.ReplaceAll(strings.ToLower(doc), strings.ToLower(name), "X")
	var kept []rune
	for _, r := range text {
		if !unicode.IsDigit(r) {
			kept = append(kept, r)
		}
	}
	return strings.Join(strings.Fields(string(kept)), " ")
}

// findTemplateComments aponta funções cujo comentário, depois de trocar o nome
// por X, é igual ao de outras funções (R10). Cada função merece explicação própria.
func findTemplateComments() []violation {
	count := map[string]int{}
	for _, record := range collectedDocs {
		count[record.normalized]++
	}
	var found []violation
	for _, record := range collectedDocs {
		if flaggedDocs[fmt.Sprintf("%s:%d", record.file, record.line)] {
			continue
		}
		if count[record.normalized] >= templateRepeatLimit {
			why := fmt.Sprintf("o mesmo comentário aparece em %d funções", count[record.normalized])
			found = append(found, violation{"R10", record.file, record.line, record.name + ": " + why})
		}
	}
	return found
}

// hasGetPrefix diz se o nome é do tipo GetAlgo / getAlgo (Get seguido de maiúscula).
func hasGetPrefix(name string) bool {
	trimmed := strings.TrimPrefix(strings.TrimPrefix(name, "Get"), "get")
	if trimmed == name || trimmed == "" {
		return false
	}
	return unicode.IsUpper(rune(trimmed[0]))
}

// checkDeclaration examina type, const e var de nível de pacote (regra R2).
func checkDeclaration(fset *token.FileSet, path string, decl *ast.GenDecl) []violation {
	var found []violation
	groupHasDoc := decl.Doc != nil && len(decl.Doc.List) > 0
	for _, spec := range decl.Specs {
		switch typed := spec.(type) {
		case *ast.TypeSpec:
			hasDoc := groupHasDoc || (typed.Doc != nil && len(typed.Doc.List) > 0)
			if typed.Name.IsExported() && !hasDoc {
				found = append(found, violation{"R2", path, fset.Position(typed.Pos()).Line, "tipo " + typed.Name.Name})
			}
			if doc := docText(decl, typed.Doc); doc != "" {
				if why := fillerReason(doc, typed.Name.Name); why != "" {
					found = append(found, violation{"R10", path, fset.Position(typed.Pos()).Line, "tipo " + typed.Name.Name + ": " + why})
				}
			}
		case *ast.ValueSpec:
			hasDoc := groupHasDoc || (typed.Doc != nil && len(typed.Doc.List) > 0)
			for _, name := range typed.Names {
				if name.IsExported() && !hasDoc {
					found = append(found, violation{"R2", path, fset.Position(name.Pos()).Line, name.Name})
				}
			}
		}
	}
	return found
}

// docText devolve o comentário de um type: o do próprio spec, ou o do grupo
// quando o type é o único do grupo. Vazio se não houver comentário.
func docText(decl *ast.GenDecl, specDoc *ast.CommentGroup) string {
	if specDoc != nil && len(specDoc.List) > 0 {
		return specDoc.Text()
	}
	if decl.Doc != nil && len(decl.Specs) == 1 {
		return decl.Doc.Text()
	}
	return ""
}

// checkForbiddenCalls procura panic, log.Fatal e os.Exit em pacotes que não
// são o main (R6, R7). Só o main decide encerrar o programa.
func checkForbiddenCalls(fset *token.FileSet, path string, file *ast.File) []violation {
	var found []violation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		line := fset.Position(call.Pos()).Line
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			if fun.Name == "panic" {
				found = append(found, violation{"R6", path, line, "panic"})
			}
		case *ast.SelectorExpr:
			if pkg, ok := fun.X.(*ast.Ident); ok && isFatalCall(pkg.Name, fun.Sel.Name) {
				found = append(found, violation{"R7", path, line, pkg.Name + "." + fun.Sel.Name})
			}
		}
		return true
	})
	return found
}

// isFatalCall reconhece log.Fatal*, log.Panic* e os.Exit.
func isFatalCall(pkg, name string) bool {
	switch pkg {
	case "log":
		return strings.HasPrefix(name, "Fatal") || strings.HasPrefix(name, "Panic")
	case "os":
		return name == "Exit"
	}
	return false
}

// printReport escreve o placar: total por regra, por pacote, e exemplos.
func printReport(found []violation, detail int) {
	byRule := map[string][]violation{}
	byPackage := map[string]int{}
	for _, item := range found {
		byRule[item.rule] = append(byRule[item.rule], item)
		byPackage[filepath.Dir(item.file)]++
	}

	fmt.Println("== Violações por regra")
	for _, rule := range ruleDescriptions {
		fmt.Printf("  %s  %5d  %s\n", rule.id, len(byRule[rule.id]), rule.text)
	}
	fmt.Printf("  TOTAL %d\n\n", len(found))

	fmt.Println("== Pior pacotes (violações)")
	for _, entry := range topPackages(byPackage, 12) {
		fmt.Printf("  %5d  %s\n", entry.count, entry.dir)
	}

	if detail <= 0 {
		return
	}
	fmt.Println()
	for _, rule := range ruleDescriptions {
		items := byRule[rule.id]
		if len(items) == 0 {
			continue
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].file != items[j].file {
				return items[i].file < items[j].file
			}
			return items[i].line < items[j].line
		})
		fmt.Printf("== %s — %s\n", rule.id, rule.text)
		for index, item := range items {
			if index >= detail {
				fmt.Printf("   ... e mais %d\n", len(items)-detail)
				break
			}
			fmt.Printf("   %s:%d  %s\n", item.file, item.line, item.what)
		}
	}
}

// packageCount é um pacote e quantas violações ele tem.
type packageCount struct {
	dir   string
	count int
}

// topPackages devolve os pacotes com mais violações, do pior para o melhor.
func topPackages(byPackage map[string]int, limit int) []packageCount {
	var all []packageCount
	for dir, count := range byPackage {
		all = append(all, packageCount{dir, count})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].count > all[j].count })
	if len(all) > limit {
		all = all[:limit]
	}
	return all
}

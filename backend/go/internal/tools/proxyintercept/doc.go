// Package proxyintercept implementa o proxy HTTP local de interceptação e as
// rotas /intercept/* que a interface usa para ver o estado, o histórico de
// capturas e adicionar links manualmente. O proxy roda em loopback e só
// intercepta respostas elegíveis pelo MIME/tamanho configurados; o download
// efetivo continua sendo responsabilidade do motor.
//
// Arquivos: handler.go (rotas /intercept/status, /intercept/history e
// /intercept); proxy.go (proxy HTTP, repasse e página de confirmação); ca.go
// (CA local, nomes de arquivo e filtros de domínio/MIME); server.go (subida do
// proxy em background e fachada para testes).
package proxyintercept

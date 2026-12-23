// Package pcloudengine é o motor de download em Go para links públicos do
// pCloud (https://u.pcloud.link/publink/show?code=<code>).
//
// Fluxo: um GET na página do link público devolve a árvore inteira da pasta
// (recursiva, com subpastas aninhadas) embutida no HTML como o objeto JS
// `var publinkData = {...}` — sem API de listagem nem cookie/sessão. Cada
// arquivo tem fileid e size; o link real de download vem da API pública
// getpublinkdownload?code=<code>&fileid=<id>, que devolve {hosts, path} e
// forma https://<hosts[0]><path>. Esse link final aceita Range requests (206).
//
// Arquivos: client.go (link, publinkData, listagem e resolução da URL de
// download); resolve.go (a mesma lista para a fila principal, com o link
// temporário pedido na hora de gravar); job.go (estado dos jobs e
// StartDownload); download.go (runDownload do sidecar, que grava sozinho);
// handler.go (rotas HTTP /pcloud/* no mux compartilhado dos motores de nuvem).
package pcloudengine

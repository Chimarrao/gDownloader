// Package onedriveengine é o motor de download OneDrive-for-Business /
// SharePoint que roda de verdade no Go (bytes de rede -> disco, com retomada),
// lado a lado com o motor do Rust.
//
// Fluxo "my site": o link que o usuário cola (formato
// https://<tenant>-my.sharepoint.com/:f:/g/personal/<user>/<token>) é um link
// de compartilhamento público/anônimo. Visitá-lo concede um cookie FedAuth
// anônimo (escopo só naquela pasta) via Set-Cookie, e redireciona pra URL de
// navegação (.../_layouts/15/onedrive.aspx?id=<caminho-servidor>) — o caminho
// server-relative da pasta raiz vem desse "id=". Com esse cookie já no client,
// a API REST do SharePoint (_api/web/GetFolderByServerRelativeUrl) lista
// arquivos/subpastas recursivamente, e o endpoint de download
// (_layouts/15/download.aspx?SourceUrl=...) baixa com suporte a Range
// (resume). A URL de navegação crua (sem primeiro visitar o link :f:) redireciona
// pra tela de login: só funciona se o cookie anônimo for obtido primeiro.
//
// Arquivos: client.go (link, bootstrap, API OData e FileInfo); job.go (estado
// dos jobs e StartDownload); download.go (runDownload, retomada e gravação);
// handler.go (rotas HTTP /onedrive/* e porta fixa compartilhada).
package onedriveengine

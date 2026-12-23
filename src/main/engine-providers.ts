/**
 * Hosts cujo download o motor Go assumiu (a coluna `provider` do banco).
 *
 * É a ÚNICA lista, e vale para os dois backends: o Go cria o motor só se ela
 * tiver algo, e o Rust deixa de restaurar e agendar esses downloads. Por isso
 * ela vai pelas duas variáveis de ambiente `GDL_ENGINE_PROVIDERS`.
 *
 * Um host só entra aqui depois de baixar tão bem pelo motor quanto baixava pelo
 * Rust (partes paralelas, retomada, limite de velocidade, retentativa, captcha,
 * Tor...), com testes provando. "Direct HTTP" são os links soltos. PixelDrain
 * baixa arquivo (/u) e lista (/l). Gofile baixa o arquivo único e a pasta /d,
 * com o cookie da sessão e os arquivos marcados. MediaFire baixa /file/ e a
 * pasta /folder/, com subpasta e o href lido na hora de gravar. Google Drive
 * baixa o arquivo e a pasta pública, com subpasta e o link lido na hora de gravar.
 * OneDrive baixa o arquivo público (?download=1) e a pasta compartilhada :f:,
 * com o cookie anônimo e a subpasta. Mega abre arquivo e pasta cifrados (AES) e decifra na gravação. TeraBox lista e prepara o arquivo pelo navegador do app (sessão logada) e o motor baixa direto do endereço dele. YouTube baixa pelo yt-dlp (vídeo, playlist, canal), com mescla, legendas, capítulos e Pack. pCloud baixa a pasta pública; o link de
 * cada arquivo é pedido na hora de gravar.
 */
export const ENGINE_PROVIDERS: readonly string[] = ['Direct HTTP', 'PixelDrain', 'Gofile', 'MediaFire', 'Google Drive', 'OneDrive', 'pCloud', 'Mega', 'Terabox', 'YouTube', 'Internet Archive', 'Drime', 'MoonDL', 'BRFiles', 'Transfer.it', 'Rapidgator', '1Fichier', 'Send.now', 'AkiraBox', 'Katfile', 'BRUpload']

/**
 * Valor de GDL_ENGINE_PROVIDERS para os backends. A variável de ambiente do
 * próprio processo, se existir, vence a lista acima: serve para testar um host
 * sem editar o código (ex.: `GDL_ENGINE_PROVIDERS="Direct HTTP" npm run dev`).
 */
export function engineProvidersEnv(env: NodeJS.ProcessEnv = process.env): string {
  return env.GDL_ENGINE_PROVIDERS ?? ENGINE_PROVIDERS.join(',')
}

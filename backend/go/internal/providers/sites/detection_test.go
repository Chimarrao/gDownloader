package sites

import "testing"

// TestDetectProviderNameParity fixa a paridade da detecção do Go com o Rust:
// cada provider valida host E formato do caminho (os casos foram copiados dos
// testes e do matches() de backend/rust/src/providers/*.rs).
//
// Exceção conhecida: pCloud. O Rust reconhece o link mas devolve "Unknown"
// porque não tem descritor de pCloud; aqui o Go devolve "pCloud" (correto).
func TestDetectProviderNameParity(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		// Mega
		{name: "mega válido", url: "https://mega.nz/file/AbCdEfGh#KeyKeyKeyKeyKeyKeyKeyKeyKeyKeyKeyKey", want: "Mega"},
		{name: "mega co nz válido", url: "https://mega.co.nz/file/AbCdEfGh", want: "Mega"},
		{name: "mega host inválido", url: "https://mega.nz.example.com/file/AbCdEfGh", want: "Direct HTTP"},
		{name: "mega outro host", url: "https://exemplo.com/mega.nz/file/abc", want: "Direct HTTP"},

		// MediaFire
		{name: "mediafire válido", url: "https://www.mediafire.com/file/abc123/x.zip/file", want: "MediaFire"},
		{name: "mediafire raiz válida", url: "https://mediafire.com/file/abc123/x.zip/file", want: "MediaFire"},
		{name: "mediafire host inválido", url: "https://mediafire.com.evil.com/file/abc123", want: "Direct HTTP"},
		{name: "mediafire outro host", url: "https://exemplo.com/mediafire.com/file/a", want: "Direct HTTP"},

		// Drime
		{name: "drime longo válido", url: "https://app.drime.cloud/drive/s/abc123XYZ?foo=bar", want: "Drime"},
		{name: "drime curto válido", url: "https://dri.me/g93uoWoSvnOqtUIkRs9mOfvlxKe6ZJ", want: "Drime"},
		{name: "drime curto www válido", url: "https://www.dri.me/g93uoWoSvnOqtUIkRs9mOfvlxKe6ZJ", want: "Drime"},
		{name: "drime caminho errado", url: "https://app.drime.cloud/drive/x/abc", want: "Direct HTTP"},
		{name: "drime host inválido", url: "https://drime.cloud/drive/s/abc", want: "Direct HTTP"},

		// 1Fichier
		{name: "1fichier válido", url: "https://1fichier.com/?abcdefghij1234567890", want: "1Fichier"},
		{name: "1fichier subdomínio css", url: "https://img.1fichier.com/favicon.ico", want: "1Fichier"},
		{name: "1fichier host inválido", url: "https://1fichier.com.evil.com/?abc", want: "Direct HTTP"},
		{name: "1fichier outro host", url: "https://exemplo.com/1fichier.com", want: "Direct HTTP"},

		// Terabox
		{name: "terabox sharing link", url: "https://www.terabox.com/sharing/link?surl=abcdef", want: "Terabox"},
		{name: "terabox app videoPlay", url: "https://www.terabox.app/portuguese/sharing/videoPlay?surl=abc", want: "Terabox"},
		{name: "terabox 1024tera link", url: "https://www.1024tera.com/sharing/link?surl=abc", want: "Terabox"},
		{name: "terabox caminho curto", url: "https://www.terabox.com/s/1AbCdEfGhIjKlMnOpQrStUv", want: "Direct HTTP"},
		{name: "terabox host inválido", url: "https://terabox.com.evil.com/sharing/link", want: "Direct HTTP"},

		// Transfer.it
		{name: "transferit válido", url: "https://transfer.it/t/JsbpUa9X0RIC", want: "Transfer.it"},
		{name: "transferit www válido", url: "https://www.transfer.it/t/JsbpUa9X0RIC", want: "Transfer.it"},
		{name: "transferit página solta", url: "https://transfer.it/features", want: "Direct HTTP"},
		{name: "transferit handle curto", url: "https://transfer.it/t/abc", want: "Direct HTTP"},

		// Send.now
		{name: "sendnow id válido", url: "https://send.now/abcdefghijkl", want: "Send.now"},
		{name: "sendnow arquivo /d/", url: "https://send.now/d/abcdef", want: "Send.now"},
		{name: "sendnow pasta /s/", url: "https://send.now/s/abc/MinhaPasta", want: "Send.now"},
		{name: "sendnow id curto inválido", url: "https://send.now/abc", want: "Direct HTTP"},
		{name: "sendnow host inválido", url: "https://send.now.evil.com/abcdefghijkl", want: "Direct HTTP"},

		// Internet Archive
		{name: "archive download id", url: "https://archive.org/download/some-item-name", want: "Internet Archive"},
		{name: "archive download arquivo", url: "https://archive.org/download/some-item-name/arquivo.zip", want: "Internet Archive"},
		{name: "archive details inválido", url: "https://archive.org/details/some-item-name", want: "Direct HTTP"},
		{name: "archive host inválido", url: "https://archive.org.evil.com/download/abc", want: "Direct HTTP"},

		// YouTube
		{name: "youtube watch", url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", want: "YouTube"},
		{name: "youtube short", url: "https://youtu.be/dQw4w9WgXcQ", want: "YouTube"},
		{name: "youtube music", url: "https://music.youtube.com/watch?v=dQw4w9WgXcQ", want: "YouTube"},
		{name: "youtube host inválido", url: "https://youtube.com.evil.com/watch?v=abc", want: "Direct HTTP"},
		{name: "youtube outro host", url: "https://exemplo.com/youtube.com", want: "Direct HTTP"},

		// OneDrive / SharePoint
		{name: "1drv válido", url: "https://1drv.ms/u/s!AbCdEfGh", want: "OneDrive"},
		{name: "sharepoint empresa /:f:/", url: "https://contoso-my.sharepoint.com/:f:/g/personal/x/AbCdEf", want: "OneDrive"},
		{name: "sharepoint arquivo /:v:/", url: "https://contoso-my.sharepoint.com/:v:/g/personal/x/AbCdEf", want: "OneDrive"},
		{name: "onedrive host inválido", url: "https://1drv.ms.evil.com/u/s!AbCdEfGh", want: "Direct HTTP"},
		{name: "sharepoint outro host", url: "https://exemplo.com/sharepoint.com", want: "Direct HTTP"},

		// pCloud (Go devolve o descritor correto; Rust devolve Unknown)
		{name: "pcloud u.pcloud.link", url: "https://u.pcloud.link/publink/show?code=kZLp1sVZlFLQy9jilHkzkJvU2G4j58M99SPk", want: "pCloud"},
		{name: "pcloud my.pcloud.com", url: "https://my.pcloud.com/publink/show?code=abc", want: "pCloud"},
		{name: "pcloud sem /publink/show", url: "https://u.pcloud.link/outra?code=abc", want: "Direct HTTP"},
		{name: "pcloud sem code", url: "https://u.pcloud.link/publink/show?foo=bar", want: "Direct HTTP"},
		{name: "pcloud host com pcloud.link no nome", url: "https://pcloud.link.evil.com/publink/show?code=abc", want: "pCloud"},

		// Google Drive
		{name: "gdrive arquivo", url: "https://drive.google.com/file/d/1AbCdEfGhIjKlMnOp/view", want: "Google Drive"},
		{name: "gdrive pasta", url: "https://drive.google.com/drive/folders/abc123", want: "Google Drive"},
		{name: "gdrive host inválido", url: "https://drive.google.com.evil.com/file/d/abc", want: "Direct HTTP"},
		{name: "gdrive outro host", url: "https://exemplo.com/drive.google.com", want: "Direct HTTP"},

		// Gofile
		{name: "gofile válido", url: "https://gofile.io/d/AbCdEf", want: "Gofile"},
		{name: "gofile www válido", url: "https://www.gofile.io/d/AbCdEf", want: "Gofile"},
		{name: "gofile host inválido", url: "https://gofile.io.evil.com/d/AbCdEf", want: "Direct HTTP"},
		{name: "gofile outro host", url: "https://exemplo.com/gofile.io/d/AbCdEf", want: "Direct HTTP"},
		{name: "gofile raiz do host", url: "https://gofile.io/", want: "Gofile"},

		// PixelDrain — matches() do Rust casa o host, mesmo sem /u ou /l.
		{name: "pixeldrain válido", url: "https://pixeldrain.com/u/AbCdEfGh", want: "PixelDrain"},
		{name: "pixeldrain www", url: "https://www.pixeldrain.com/u/AbCdEfGh", want: "PixelDrain"},
		{name: "pixeldrain lista", url: "https://pixeldrain.com/l/AbCdEfGh", want: "PixelDrain"},
		{name: "pixeldrain lista com índice", url: "https://pixeldrain.com/l/B5LnKF1N#item=0", want: "PixelDrain"},
		{name: "pixeldrain caminho estranho", url: "https://pixeldrain.com/", want: "PixelDrain"},
		{name: "pixeldrain host inválido", url: "https://pixeldrain.com.evil.com/u/abc", want: "Direct HTTP"},
		{name: "pixeldrain www falso", url: "https://www.pixeldrain.com.evil.com/u/abc", want: "Direct HTTP"},
		{name: "pixeldrain outro host", url: "https://exemplo.com/pixeldrain.com/u/abc", want: "Direct HTTP"},

		// Rapidgator
		{name: "rapidgator válido", url: "https://rapidgator.net/file/0123456789abcdef0123456789abcdef/x.rar.html", want: "Rapidgator"},
		{name: "rapidgator www válido", url: "https://www.rapidgator.net/file/abc/x.rar.html", want: "Rapidgator"},
		{name: "rapidgator caminho errado", url: "https://rapidgator.net/folder/abc", want: "Direct HTTP"},
		{name: "rapidgator host inválido", url: "https://rapidgator.net.evil.com/file/abc", want: "Direct HTTP"},

		// BRUpload
		{name: "brupload código", url: "https://www.brupload.net/1ppok7ga1hfm", want: "BRUpload"},
		{name: "brupload /d/ código", url: "https://www.brupload.net/d/1ppok7ga1hfm", want: "BRUpload"},
		{name: "brupload pasta", url: "https://www.brupload.net/users/Victxor/91479", want: "BRUpload"},
		{name: "brupload login inválido", url: "https://www.brupload.net/login.html", want: "Direct HTTP"},
		{name: "brupload host inválido", url: "https://brupload.net.evil.com/1ppok7ga1hfm", want: "Direct HTTP"},

		// BRFiles
		{name: "brfiles arquivo", url: "https://brfiles.com/f/MoQFnG5r/x.mkv", want: "BRFiles"},
		{name: "brfiles pasta", url: "https://brfiles.com/d/kAZST1Am/", want: "BRFiles"},
		{name: "brfiles login inválido", url: "https://brfiles.com/login", want: "Direct HTTP"},
		{name: "brfiles host inválido", url: "https://brfiles.com.evil.com/f/abc/x", want: "Direct HTTP"},

		// MoonDL
		{name: "moondl válido", url: "https://moondl.com/AbCdEfGh/arquivo", want: "MoonDL"},
		{name: "moondl www válido", url: "https://www.moondl.com/AbCdEfGh", want: "MoonDL"},
		{name: "moondl código curto", url: "https://moondl.com/abc", want: "Direct HTTP"},
		{name: "moondl host inválido", url: "https://moondl.com.evil.com/AbCdEfGh", want: "Direct HTTP"},

		// AkiraBox
		{name: "akirabox arquivo", url: "https://akirabox.to/qPez4W5ga3OY/file", want: "AkiraBox"},
		{name: "akirabox login inválido", url: "https://akirabox.to/login", want: "Direct HTTP"},
		{name: "akirabox host inválido", url: "https://akirabox.to.evil.com/abc/file", want: "Direct HTTP"},

		// Katfile
		{name: "katfile com", url: "https://katfile.com/ze10oetzv9ev", want: "Katfile"},
		{name: "katfile ws", url: "https://katfile.ws/q67xbqjuow5x", want: "Katfile"},
		{name: "katfile space", url: "https://katfile.space/g6k5ygw57j9g", want: "Katfile"},
		{name: "katfile login inválido", url: "https://katfile.com/login", want: "Direct HTTP"},
		{name: "katfile login.html inválido", url: "https://katfile.ws/login.html", want: "Direct HTTP"},
		{name: "katfile host inválido", url: "https://katfile.com.evil.com/ze10oetzv9ev", want: "Direct HTTP"},

		// Direct HTTP e inválidas
		{name: "direct http", url: "https://exemplo.com/arquivo.zip", want: "Direct HTTP"},
		{name: "direct http http", url: "http://exemplo.com/a.bin", want: "Direct HTTP"},
		{name: "esquema ftp não reconhecido", url: "ftp://exemplo.com/a.zip", want: ""},
		{name: "texto solto não reconhecido", url: "não é url", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectProviderName(tc.url)
			if got != tc.want {
				t.Errorf("DetectProviderName(%q) = %q, quer %q", tc.url, got, tc.want)
			}
		})
	}
}

use gdownloader_backend::providers::{
    akirabox::AkiraboxProvider,
    brupload::BruploadProvider,
    detect_provider,
    katfile::KatfileProvider,
};

#[test]
fn detect_provider_recognizes_newer_hosters() {
    let cases = [
        ("https://akirabox.to/qPez4W5ga3OY/file", "AkiraBox"),
        ("https://brupload.net/xaovuuhx2ry6", "BRUpload"),
        ("https://katfile.com/u1ifmhkgsyjx", "Katfile"),
    ];

    for (url, expected) in cases {
        let detected = detect_provider(url).expect("provider reconhecido");
        assert_eq!(detected.name(), expected, "url: {url}");
    }
}

#[test]
fn direct_matches_cover_supported_aliases() {
    assert!(AkiraboxProvider::matches("https://akirabox.to/qPez4W5ga3OY/file"));
    assert!(BruploadProvider::matches("https://brupload.net/xaovuuhx2ry6"));
    assert!(KatfileProvider::matches("https://katfile.ws/u1ifmhkgsyjx"));
}

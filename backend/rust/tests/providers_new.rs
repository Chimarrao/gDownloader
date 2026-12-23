use gdownloader_backend::providers::{
    brupload::BruploadProvider,
    detect_provider,
};

#[test]
fn detect_provider_recognizes_newer_hosters() {
    let cases = [
        ("https://brupload.net/xaovuuhx2ry6", "BRUpload"),
    ];

    for (url, expected) in cases {
        let detected = detect_provider(url).expect("provider reconhecido");
        assert_eq!(detected.name(), expected, "url: {url}");
    }
}

#[test]
fn direct_matches_cover_supported_aliases() {
    assert!(BruploadProvider::matches("https://brupload.net/xaovuuhx2ry6"));
}

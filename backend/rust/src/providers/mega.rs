//! Ajudantes de criptografia do Mega que o Transfer.it ainda usa (o Transfer.it é um serviço do
//! Mega e usa as mesmas chaves). O provider do Mega em si (links de arquivo e de pasta, listagem,
//! download e retomada) foi para o Go: backend/go/internal/providers/sites/mega*.go e
//! internal/engine/mega.go. Este arquivo some quando o Transfer.it migrar.

use base64::Engine;
use cbc::Decryptor;
use cipher::{block_padding::NoPadding, BlockDecryptMut, KeyIvInit};
use serde_json::Value;

type Aes128CbcDec = Decryptor<aes::Aes128>;

pub struct MegaProvider;

impl MegaProvider {
    pub fn mega_base64_decode(input: &str) -> Vec<u8> {
        let mut normalized = input.trim().replace('-', "+").replace('_', "/");
        while normalized.len() % 4 != 0 {
            normalized.push('=');
        }

        base64::engine::general_purpose::STANDARD
            .decode(normalized)
            .unwrap_or_default()
    }

    pub fn derive_key_and_iv(key_bytes: &[u8]) -> ([u8; 16], [u8; 16]) {
        if key_bytes.len() < 32 {
            let mut key = [0u8; 16];
            let len = key_bytes.len().min(16);
            key[..len].copy_from_slice(&key_bytes[..len]);
            return (key, [0u8; 16]);
        }

        let mut aes_key = [0u8; 16];
        for i in 0..16 {
            aes_key[i] = key_bytes[i] ^ key_bytes[i + 16];
        }

        let mut iv = [0u8; 16];
        iv[..8].copy_from_slice(&key_bytes[16..24]);

        (aes_key, iv)
    }

    pub fn derive_attr_key_from_node_key(node_key: &[u8], is_file: bool) -> Option<[u8; 16]> {
        if is_file && node_key.len() >= 32 {
            let mut key = [0u8; 16];
            for i in 0..16 {
                key[i] = node_key[i] ^ node_key[i + 16];
            }
            return Some(key);
        }

        if node_key.len() >= 16 {
            let mut key = [0u8; 16];
            key.copy_from_slice(&node_key[..16]);
            return Some(key);
        }

        None
    }

    pub fn decrypt_attributes_name(attr_b64: &str, attr_key: &[u8]) -> Option<String> {
        if attr_key.len() < 16 || attr_b64.trim().is_empty() {
            return None;
        }

        let mut encrypted = Self::mega_base64_decode(attr_b64);
        if encrypted.is_empty() || encrypted.len() % 16 != 0 {
            return None;
        }

        let decrypted = Aes128CbcDec::new_from_slices(&attr_key[..16], &[0u8; 16])
            .ok()?
            .decrypt_padded_mut::<NoPadding>(&mut encrypted)
            .ok()?;

        let trimmed = decrypted
            .iter()
            .copied()
            .take_while(|byte| *byte != 0)
            .collect::<Vec<_>>();
        let decoded = String::from_utf8(trimmed).ok()?;
        let payload = decoded.strip_prefix("MEGA").unwrap_or(&decoded);
        let json_start = payload.find('{')?;
        let attrs: Value = serde_json::from_str(&payload[json_start..]).ok()?;
        attrs["n"].as_str().map(|value| value.to_string())
    }
}

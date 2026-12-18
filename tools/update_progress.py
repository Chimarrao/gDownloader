#!/usr/bin/env python3
"""Atualiza sozinho o bloco de PLACAR do prompt.txt e do painel em docs/migracao-go.md.

Por quê: quem trabalha neste projeto (pessoa ou IA) pode ficar sem crédito sem
avisar. Se o estado dependesse de alguém lembrar de escrevê-lo, o próximo chat
começaria no escuro. Este script lê o estado REAL (o verificador de legibilidade
e o git) e reescreve o bloco entre os marcadores abaixo, então o estado nunca
fica velho. Rode a cada commit de pacote, ANTES de commitar:

    python3 tools/update_progress.py

Marcadores (não apague): no prompt.txt e no docs/migracao-go.md
    <!-- AUTO:PLACAR -->  ...gerado...  <!-- /AUTO:PLACAR -->

O texto fora dos marcadores é escrito à mão e este script nunca o toca.
"""
import datetime
import os
import re
import subprocess
import sys
from collections import Counter, defaultdict

RAIZ = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
GO = os.path.join(RAIZ, "backend", "go")
ALVOS = [
    os.path.join(RAIZ, "prompt.txt"),
    os.path.join(RAIZ, "docs", "migracao-go.md"),
]
# Ponto de partida da migração (tag rust-final): serve para calcular o quanto já saiu do Rust.
RUST_INICIO = {"linhas": 26512, "hosts": 22, "rotas": 61}
INICIO = "<!-- AUTO:PLACAR -->"
FIM = "<!-- /AUTO:PLACAR -->"


def rodar(comando, pasta):
    """Executa um comando e devolve a saída de texto (ou aborta com a mensagem de erro)."""
    resultado = subprocess.run(comando, cwd=pasta, capture_output=True, text=True)
    if resultado.returncode not in (0, 1):  # o verificador sai com 1 quando há violação
        sys.exit(f"falhou: {' '.join(comando)}\n{resultado.stderr}")
    return resultado.stdout


def ler_placar():
    """Roda o verificador e devolve (violações por regra, violações por pacote)."""
    saida = rodar(["go", "run", "./cmd/readability", "-detail", "5000"], GO)
    por_regra = Counter()
    por_pacote = defaultdict(Counter)
    regra_atual = None
    for linha in saida.splitlines():
        cabecalho = re.match(r"== (R\d+) —", linha)
        if cabecalho:
            regra_atual = cabecalho.group(1)
            continue
        ocorrencia = re.match(r"\s+(\S+?):(\d+)\s+", linha)
        if ocorrencia and regra_atual:
            arquivo = ocorrencia.group(1)
            pacote = os.path.dirname(arquivo) or "."
            por_regra[regra_atual] += 1
            por_pacote[pacote][regra_atual] += 1
    return por_regra, por_pacote


def pacotes_existentes():
    """Lista todas as pastas de backend/go que têm código Go (fora de testes)."""
    pacotes = set()
    for pasta, _, arquivos in os.walk(GO):
        if any(a.endswith(".go") and not a.endswith("_test.go") for a in arquivos):
            relativa = os.path.relpath(pasta, GO)
            pacotes.add("." if relativa == "." else relativa)
    return pacotes


def medir_rust():
    """Mede o que ainda existe no backend Rust: linhas, arquivos de site (host) e rotas HTTP."""
    src = os.path.join(RAIZ, "backend", "rust", "src")
    if not os.path.isdir(src):
        return {"linhas": 0, "hosts": 0, "rotas": 0}
    linhas = 0
    for pasta, _, arquivos in os.walk(src):
        for nome in arquivos:
            if nome.endswith(".rs"):
                linhas += sum(1 for _ in open(os.path.join(pasta, nome), encoding="utf-8", errors="ignore"))
    providers = os.path.join(src, "providers")
    hosts = 0
    if os.path.isdir(providers):
        hosts = sum(1 for n in os.listdir(providers) if n.endswith(".rs") and n != "mod.rs")
    rotas = 0
    lib = os.path.join(src, "lib.rs")
    if os.path.exists(lib):
        rotas = open(lib, encoding="utf-8", errors="ignore").read().count(".route(")
    return {"linhas": linhas, "hosts": hosts, "rotas": rotas}


def porcentagem_saiu(atual, inicio):
    """Quanto já saiu do Rust, em %, em relação ao ponto de partida."""
    return round(100 * (inicio - atual) / inicio) if inicio else 0


def montar_bloco(por_regra, por_pacote):
    """Monta o texto markdown do bloco de placar."""
    head = rodar(["git", "rev-parse", "--short", "HEAD"], RAIZ).strip()
    hoje = datetime.date.today().isoformat()
    total = sum(por_regra.values())

    rust = medir_rust()
    linhas = [INICIO, f"(gerado por tools/update_progress.py em {hoje}, HEAD {head}; NÃO edite à mão)", ""]
    linhas.append("PLACAR DA MIGRAÇÃO (meta: tudo em 0 e backend/rust apagado):")
    for chave, rotulo in (("linhas", "linhas de Rust"), ("hosts", "arquivos de site (host) no Rust"), ("rotas", "rotas HTTP no Rust")):
        saiu = porcentagem_saiu(rust[chave], RUST_INICIO[chave])
        linhas.append(f"  {rotulo}: {rust[chave]} (início {RUST_INICIO[chave]}; já saiu {saiu}%)")
    linhas.append("")
    linhas.append(f"PLACAR DE LEGIBILIDADE: TOTAL {total} violações (meta: 0)")
    for regra in sorted(por_regra, key=lambda r: int(r[1:])):
        linhas.append(f"  {regra}: {por_regra[regra]}")

    linhas += ["", "Pacotes com violações (do pior para o melhor):"]
    ordenado = sorted(por_pacote.items(), key=lambda kv: -sum(kv[1].values()))
    for pacote, contagem in ordenado:
        detalhe = ", ".join(f"{r}={contagem[r]}" for r in sorted(contagem, key=lambda r: int(r[1:])))
        linhas.append(f"  {sum(contagem.values()):4d}  {pacote}  ({detalhe})")

    prontos = sorted(pacotes_existentes() - set(por_pacote))
    linhas += ["", f"Pacotes JÁ padronizados, com zero violações ({len(prontos)}):", "  " + ", ".join(prontos)]
    linhas += [
        "",
        "PRÓXIMO PASSO: o primeiro item da lista PENDENTE da §0 (fase e item), ou o site da fila da Fase 3.",
        FIM,
    ]
    return "\n".join(linhas)


def gravar(caminho, bloco):
    """Troca o bloco entre os marcadores. Se o arquivo não tiver marcadores, avisa e não mexe."""
    if not os.path.exists(caminho):
        return False
    texto = open(caminho, encoding="utf-8").read()
    padrao = re.compile(re.escape(INICIO) + r".*?" + re.escape(FIM), re.DOTALL)
    if not padrao.search(texto):
        print(f"aviso: {os.path.relpath(caminho, RAIZ)} não tem os marcadores {INICIO} ... {FIM}")
        return False
    novo = padrao.sub(lambda _: bloco, texto, count=1)
    open(caminho, "w", encoding="utf-8").write(novo)
    return True


def main():
    por_regra, por_pacote = ler_placar()
    bloco = montar_bloco(por_regra, por_pacote)
    for alvo in ALVOS:
        if gravar(alvo, bloco):
            print("atualizado:", os.path.relpath(alvo, RAIZ))
    print(f"placar: {sum(por_regra.values())} violações em {len(por_pacote)} pacotes")


if __name__ == "__main__":
    main()

# Instalar ARAH Harness

Guia premium para adicionar o kernel ARAH a **qualquer repositório** — greenfield ou brownfield — e ativar a dimensão TechOrganism.

**Upstream:** [sraphaz/arah-harness](https://github.com/sraphaz/arah-harness) · **Release:** [mais recente](https://github.com/sraphaz/arah-harness/releases/latest)

---

## CLI Go (recomendado: Linux, macOS e Windows)

Baixe o binário do [Release mais recente](https://github.com/sraphaz/arah-harness/releases/latest)
ou compile com Go: `go install github.com/sraphaz/arah-harness/cmd/arah@latest`. Depois:

```bash
cd meu-projeto
arah install --minimal      # não sobrescreve arquivos existentes
arah integrate claude       # ou: arah integrate cursor
arah integrate ci           # guard no pull request (docs/GUARD.md)
arah doctor
```

`arah update --force` reaplica o kernel depois de atualizar o binário e preserva
`arah.config.yaml`, `AGENTS.md` e o modo instalado.

| Precisa de PowerShell 7 (`pwsh`) | Não precisa |
|---|---|
| `discover`, `organism`, `evolve`, `regenerate`, `metrics`, `release cut`, hooks do Cursor, workflow `agents-validate` (o runner do GitHub já tem) | `install`, `update`, `integrate`, `guard`, `task`, `evidence`, `events`, `mcp serve`, `doctor`, `sync-check`, `validate`, `gates`, `domain sync`, `export-graph`, `skill`, `hooks install` |

---

## CLI PowerShell — em 3 comandos

```powershell
git clone https://github.com/sraphaz/arah-harness.git $env:USERPROFILE\arah-harness
cd C:\caminho\para\meu-projeto

powershell -ExecutionPolicy Bypass -File $env:USERPROFILE\arah-harness\cli\arah.ps1 install `
  -ProjectName "meu-projeto"
```

### Modo mínimo (manifests + gates)

Para adoção leve sem organismo/bus no primeiro dia:

```powershell
powershell -File $env:USERPROFILE\arah-harness\cli\arah.ps1 install `
  -ProjectName "meu-projeto" -Minimal
```

Isso anota `organism.enabled: false` em `arah.config.yaml`. **Upgrade path:**

```powershell
# remova o bloco organism: minimal (ou enabled: true) e:
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 regenerate -Target . -UpdateKernel
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 discover -Target .
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 organism bootstrap -Target .
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 hooks install -Target .
```

Ative o organismo (recomendado desde a v0.3):

```powershell
$env:ARAH_HARNESS_PATH = "$env:USERPROFILE\arah-harness"
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 regenerate -Target . -UpdateKernel
```

Revise `docs/_meta/*.proposed.yaml` → ajuste `arah.config.yaml` → commit → PR.

---

## Variantes de layout

### Clone irmão (padrão IAutos)

```powershell
cd C:\caminho\para
git clone https://github.com/sraphaz/arah-harness.git arah-harness
cd meu-projeto
powershell -ExecutionPolicy Bypass -File ..\arah-harness\cli\arah.ps1 install -ProjectName "meu-projeto"
```

### Path fixo

```powershell
$env:ARAH_HARNESS_PATH = "C:\caminho\para\arah-harness"
powershell -ExecutionPolicy Bypass -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 install -ProjectName "meu-projeto"
```

---

## O que o `install` coloca no repo

| Artefato | Descrição |
|----------|-----------|
| `.agents/` | 11 operacionais + domain advisors + coreografia |
| `.skills/` | Skills executáveis (incl. TechOrganism) |
| `scripts/agents/` · `scripts/harness/` | Orquestração, gates, discover/evolve/regenerate |
| `.cursor/hooks.json` | Domain review + live session |
| `arah.config.yaml` | Config do projeto (**edite**) |
| `AGENTS.md` | Manual operacional (só se não existir) |
| `.github/workflows/agents-validate.yml` | CI de manifests + graph |
| `.arah-version` | Pin da versão do harness |

**Brownfield:** sem `-Force`, arquivos existentes não são sobrescritos. Mescle a seção ARAH manualmente se já houver `AGENTS.md`.

---

## Configurar `arah.config.yaml`

```yaml
harness:
  source: sraphaz/arah-harness
  version: "0.8.0"
  repository: https://github.com/sraphaz/arah-harness
  release: v0.8.0

project:
  name: meu-projeto
  stack: fullstack

tests:
  backend: "dotnet test"
  frontend: "npm test"
  all: "npm test && dotnet test"

domains:
  - id: meu-dominio
    name: Meu Domínio
    description: Regras de negócio desta área
    paths:
      - src/meu-dominio/**
    enrich: |
      Contexto que agentes devem respeitar.
    validate: |
      Invariantes a verificar no PR.
```

### Deixar o TechOrganism propor

```powershell
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 discover -Target .
# revise docs/_meta/discovery.proposed.yaml
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 discover -Target . -Apply   # opcional
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 domain sync -Target .
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 organism bootstrap -Target .
```

Detalhe: [TECHORGANISM.md](TECHORGANISM.md).

---

## Overlay local (monorepos)

Crie `.agents/choreography.<projeto>.yaml` com regras de path do seu monorepo (`packages/**`, `apps/**`, …).  
Referência: [choreography.iautos.yaml](https://github.com/sraphaz/iautos/blob/main/.agents/choreography.iautos.yaml).

Overlays sobrevivem a `update` / `regenerate`.

---

## Validar

```powershell
./scripts/agents/validate-manifests.ps1
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 export-graph -Target .
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 doctor -Target .
```

---

## Binários do release — verificar checksum, assinatura e provenance

A partir da **v0.5.1**, cada Release publica binários do CLI `arah` para
linux/darwin (amd64 + arm64) e windows (amd64), acompanhados de
`SHA256SUMS.txt`, assinatura keyless (Cosign/Sigstore) e SBOM (CycloneDX).

```bash
# 1. Baixar binário + checksums + bundle de assinatura (exemplo: linux/amd64)
gh release download vX.Y.Z --repo sraphaz/arah-harness \
  --pattern 'arah-vX.Y.Z-linux-amd64' --pattern 'SHA256SUMS.txt*'

# 2. Verificar o checksum
sha256sum --check --ignore-missing SHA256SUMS.txt

# 3. Verificar a assinatura keyless (identidade OIDC do workflow de release)
cosign verify-blob SHA256SUMS.txt \
  --bundle SHA256SUMS.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/sraphaz/arah-harness/\.github/workflows/release\.yml@' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com

# 4. (Opcional) Verificar a provenance SLSA do binário
gh attestation verify arah-vX.Y.Z-linux-amd64 --repo sraphaz/arah-harness
```

No Windows (PowerShell), o checksum pode ser conferido com:

```powershell
Get-FileHash .\arah-vX.Y.Z-windows-amd64.exe -Algorithm SHA256
Select-String 'windows-amd64' .\SHA256SUMS.txt
```

Não há chave privada para gerenciar: a assinatura usa certificado efêmero
(Fulcio) ligado à identidade do workflow `release.yml` deste repositório,
com registro público de transparência (Rekor).

---

## Primeiro commit no repo-alvo

```powershell
git add .agents .skills scripts .cursor arah.config.yaml .arah-version .github AGENTS.md docs
git commit -m "chore: bootstrap ARAH Harness"
```

---

## Manutenção e evolução

| Objetivo | Comando |
|----------|---------|
| Homeostase completa (recomendado) | `arah regenerate -UpdateKernel -Force` |
| Só reaplicar kernel | `arah update -Force` |
| Detectar drift | `arah sync-check` |
| Self-learning | `arah evolve` |
| Redefinir organismo | `arah organism bootstrap -Force` |
| Migrar estado legado → quente/frio | `arah migrate-state` |
| Compactar eventos pending | `arah compact` |
| Instalar pre-commit hooks | `arah hooks install` |

```powershell
# Receber a versão atual em consumidor existente
git -C $env:ARAH_HARNESS_PATH pull
powershell -File $env:ARAH_HARNESS_PATH\cli\arah.ps1 regenerate `
  -Target . -UpdateKernel -Force
```

Isso reaplica o kernel, rediscovery, rebootstrap, evolve, grafo e doctor — e deixa sugestões em `docs/_meta/` para o repositório evoluir via PR.

---

## CI no repo-alvo

O workflow `agents-validate.yml` vem no `init`. Para drift-check opcional:

| Variável | Exemplo |
|----------|---------|
| `ARAH_HARNESS_PATH` | `../arah-harness` (checkout paralelo no CI) |

---

## Próximos passos

1. Checklist: [BOOTSTRAP.md](BOOTSTRAP.md)  
2. Método: [METHOD.md](METHOD.md)  
3. TechOrganism: [TECHORGANISM.md](TECHORGANISM.md)  
4. Migração Arah legado: [MIGRATION_FROM_ARAH.md](MIGRATION_FROM_ARAH.md)  
5. Exemplo real: [sraphaz/iautos](https://github.com/sraphaz/iautos)  

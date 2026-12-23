# Modo automático (guard)

O ARAH olha o que mudou no repositório e decide se precisa aparecer. O agente não chama nada, e o que ele diz não muda a decisão.

| Mudança | O que acontece |
|---|---|
| Nenhuma | nada |
| Só documentação ou imagens | registra em silêncio |
| Código | roda `verification.required`; só fala se falhar |
| Área sensível | roda os checks e avisa você |
| Teste apagado ou regra do ARAH alterada | pergunta ao agente uma vez e chama você |

Se um check falha, o agente recebe a saída e tenta corrigir. Depois de `max_attempts` tentativas, o ARAH para de insistir e avisa você.

## Ligar

```bash
arah integrate claude   # hooks do Claude Code
arah integrate ci       # .github/workflows/arah-guard.yml
```

No GitHub, marque `arah-guard` como check obrigatório da `main` ([como](BRANCH_PROTECTION.md)). O workflow baixa a versão publicada do ARAH. Prepare nele as ferramentas que seus checks usam (Node, Go…).

Sem check declarado, o ARAH só registra o código comum como não verificado. Em área sensível, ele avisa você e o CI falha.

## Configurar

```yaml
guard:
  mode: enforce        # enforce | observe (só registra) | off
  max_attempts: 2      # 0 a 5
  sensitive:           # substitui os padrões
    - id: pagamentos
      paths: ["src/pagamentos/**", "**/*pix*"]
      checks: [test-pagamentos]   # extras, de verification.checks
  low_risk: ["docs/**", "**/*.md"]
  tests: ["**/*_test.go", "tests/**"]
```

Sem `sensitive`, valem padrões por nome de arquivo: pagamento, login, senha, migration, deploy e workflows. Eles erram para os dois lados, então liste as áreas do seu projeto.

## CI

`arah guard ci -base origin/main` usa as regras da branch de destino. Um PR não consegue afrouxar a regra que o julga.

| Situação | Resultado |
|---|---|
| Check falhou | falha, mesmo com aprovação |
| Teste apagado ou regra alterada | falha até haver aprovação (rótulo `arah-approved`) |
| Área sensível sem check declarado | falha até haver aprovação |
| Área sensível com checks passando | passa, com aviso no log |

O primeiro PR, que instala o ARAH, é conferido com a configuração que ele mesmo traz, porque a branch de destino ainda não tem uma. Revise-o com atenção.

**O workflow roda na versão do próprio PR**, então um PR pode trocá-lo por um que sempre passa. Para fechar essa porta, exija a sua revisão em `.github/workflows/`, `.claude/` e `arah.config.yaml` com um arquivo `CODEOWNERS` e a opção "Require review from Code Owners" na proteção da `main`.

## Está ajudando?

```bash
arah guard report -days 14
```

Mostra quantas vezes o ARAH agiu, por risco e resultado, e quantas falhas o agente corrigiu depois do aviso. Se esse número ficar em zero por semanas, os checks não estão pegando nada que o agente já não pegasse.

## Limites

- **Escopo:** sem tarefa declarada, o ARAH não sabe o que foi combinado. Para isso existe [`arah task`](EXECUTION_CONTROL.md).
- **Autoria:** mudanças suas ou de outra sessão na mesma pasta contam como da sessão atual. Em um worktree criado no meio da sessão, commits que a branch já tinha podem entrar na conta: o ARAH prefere conferir a mais.
- **Estado local:** um agente com shell consegue editar `.arah/local/` ou `.claude/settings.json`. O CI, com a revisão obrigatória acima, é a barreira de verdade.
- **Teste enfraquecido:** o ARAH vê teste apagado, não teste que ficou mais fraco.
- **Aprovação:** qualquer pessoa ou agente com permissão de escrita pode pôr o rótulo.
- **Tempo:** ao fim da sessão, todos os checks juntos têm 28 minutos. Passou disso, conta como falha.
- **Subagentes:** enquanto um roda em segundo plano, a conferência espera o fim.
- **Cursor:** por ora, só o CI cobre. O hook automático é do Claude Code.

# AGENTS.md

**Projeto:** {{PROJECT_NAME}} · regras do ARAH {{HARNESS_VERSION}}

- Altere só o que o pedido exige. Se precisar ir além, diga antes.
- Não apague nem enfraqueça testes, e não mude `verification` ou `guard` em `arah.config.yaml` sem o usuário pedir.
- Mudanças entram por pull request. O merge é de uma pessoa.
- Ao terminar, diga o que mudou e o que não conseguiu verificar.

O ARAH confere o diff sozinho quando você termina. Não há comando a executar: se algo falhar, você recebe o motivo.

## Trabalho maior (opcional)

Quando houver um escopo combinado, registre-o. O ARAH recusa mudanças fora dele:

```bash
arah task create -objective "…" -area backend -paths "src/**"
arah task complete -task-id task-… -evidence "src/x.ts updated"
```

Agentes e skills do projeto: `.agents/README.md` e `arah skill list`.

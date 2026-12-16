# API implementada — v0.1

Prefixo `/api/v1`, JSON, moeda em centavos inteiros, datas `YYYY-MM-DD`, competência `YYYY-MM`. Erros: `{ "error": "mensagem" }`. HTTP 400 validação, 401 sessão, 403 CSRF/origem, 404 inexistente/não autorizado, 409 versão/idempotência, 429 tentativas, 500 falha interna.

Autenticação: cookie `mf_session` HttpOnly, SameSite Strict, Secure sob origem HTTPS, 24 horas. `GET /me` fornece o token CSRF da sessão. Mutações exigem `Origin` igual a `MF_ORIGIN` e `X-CSRF-Token`; login exige origem, sem CSRF prévio.

| Método | Caminho | Contrato |
|---|---|---|
| GET | `/api/health` | Saúde, fora do prefixo v1 |
| GET | `/config` | `{demo:boolean}` |
| POST | `/sessions` | `{email,password}` → usuário e CSRF |
| DELETE | `/sessions/current` | Revoga a sessão atual |
| GET | `/me` | `{id,household_id,name,email,csrf}` |
| GET / POST | `/accounts` | Lista apenas contas próprias / cria `{name,kind,opening_cents,opening_date}` |
| GET / POST | `/categories` | Lista categorias da família / cria `{name,type}` |
| GET | `/transactions?month=2026-11&context=personal&offset=0&limit=100` | `{items,total,offset,limit}`; contexto `personal` ou `household` |
| POST | `/transactions` | Cria lançamento; obrigatório header `Idempotency-Key` de 16–100 caracteres |
| PATCH | `/transactions/{id}` | `{version,action,amount_cents?,paid_date?,description?}`; `pay`, `edit` ou `cancel`; apenas titular |
| GET | `/dashboard?month=2026-11&context=personal` | Totais, mês anterior, seis meses, categorias, saldos, recentes e próximos |
| GET / POST | `/recurring-rules` | Regras próprias / cria `{description,amount_cents,day,account_id,category_id,starts_on,type,frequency,ends_on,shared}` |
| POST | `/recurring-rules/generate` | `{month}` → `{created}`. Gera receitas e despesas pendentes, uma por regra e competência. |
| PATCH | `/recurring-rules/{id}/sharing` | `{shared}` aplica a visibilidade da regra de despesa às suas ocorrências pendentes. |
| DELETE | `/recurring-rules/{id}` | Desativa uma regra própria, preservando todos os lançamentos gerados. Retorna `{id}`. |
| PATCH | `/settings` | `{name,current_password?,new_password?}` → `{ok,login_required}` |

Exemplo de criação pendente:

```json
{
  "type": "expense",
  "description": "Energia",
  "amount_cents": 28000,
  "account_id": 1,
  "destination_id": null,
  "category_id": 5,
  "date": "2026-11-05",
  "competence": "2026-11",
  "due_date": "2026-11-18",
  "status": "pending",
  "paid_date": null,
  "visibility": "private"
}
```

IDs são exemplos: use os retornados pelos cadastros. Tipos: `income`, `expense`, `transfer`. Transferências exigem destino próprio diferente, categoria nula, estado pago e visibilidade privada. Pendentes não possuem data de pagamento. O valor máximo por lançamento é 100.000.000.000 centavos; o mínimo é 1. Datas admitidas entre 2000 e 2100.

Pagamento preservando os R$ 280,00 previstos:

```json
{"version":1,"action":"pay","amount_cents":31740,"paid_date":"2026-11-05"}
```

`balance_cents` no dashboard é saldo **atual**, não saldo histórico do mês selecionado. `available_cents` é nulo fora do mês atual. No contexto da casa ambos são nulos e as contas são omitidas. Lançamentos compartilhados de outra pessoa retornam `account_id:0` e `account:"Conta privada"`.

## Agenda recorrente

Em `/recurring-rules`, `type` aceita `expense` ou `income` e `frequency` aceita `monthly` ou `annual`. Quando omitidos, os padrões são `expense` e `monthly`. Use `starts_on` no formato `AAAA-MM` e `day` de 1 a 31. Uma regra anual repete a ocorrência no mês de `starts_on`. O dia é ajustado ao último dia dos meses mais curtos.

`ends_on` é opcional. Quando preenchido, deve ser uma data inclusiva em `AAAA-MM-DD` igual ou posterior à primeira ocorrência. A projeção inclui as regras válidas imediatamente. Quando se gera um lançamento para aquela regra e competência, a projeção passa a usar o lançamento correspondente.

Quando `shared=true`, as despesas geradas ficam em Nossa casa com seu valor integral. No planejamento pessoal, o rateio padrão usa as rendas confirmadas do mês corrente, mesmo para uma ocorrência futura. Um rateio manual salvo para uma ocorrência prevalece. Valores já realizados seguem o caixa registrado.

## Projeção de caixa pessoal

`GET /api/v1/planning/forecast?months=12` exige sessão e aceita `3`, `6` ou `12` meses, contando o mês corrente. Sem parâmetro, projeta 12 meses. A data-base (`as_of`) fecha o realizado do mês atual. A projeção parte do saldo atual no primeiro dia do mês seguinte e termina no último dia do horizonte. A consulta usa as contas e os compromissos do usuário autenticado.

- `opening_cents` é o saldo atual das contas. `minimum_cents` considera esse saldo e os fechamentos diários. `first_negative_date` aparece se algum desses saldos for negativo.
- `month_to_date` retorna entradas recebidas e saídas pagas nas contas pessoais desde o primeiro dia do mês até a data-base, além do saldo atual. Transferências entre as contas incluídas se anulam. O pagamento de fatura entra quando sai da conta.
- `days` e `months` retornam `date` (`AAAA-MM-DD` ou `AAAA-MM`), `income_cents`, `expense_cents` e `balance_cents`. Ambas as séries contêm apenas meses futuros. Pendências vencidas no mês atual ou em meses anteriores ficam fora da projeção.
- `events` contém `source` (`transaction`, `recurring` ou `invoice`), `source_id`, `kind`, `description`, `due_date`, `cash_date` e `amount_cents`. Apenas eventos com vencimento em meses futuros entram no calendário da projeção. `provision_expenses` lista as despesas pendentes que podem ser vinculadas a uma provisão.
- `budget_through` é a data da próxima renda pendente dentro do horizonte ou o último dia do primeiro mês projetado. `committed_cents` soma as saídas até essa data, inclusive. `available_cents` subtrai os compromissos do saldo atual. `daily_limit_cents` divide o valor positivo pelos dias até a próxima renda futura e retorna `null` quando o cálculo não se aplica.

### Complementos do planejamento

| Método | Rota sob `/api/v1` | Operação |
|---|---|---|
| PUT | `/planning/provisions` | Cria ou atualiza uma provisão com `id` (zero para criar), `name`, `target_cents`, `reserved_cents`, `due_date` e `transaction_id` opcional. |
| GET / POST | `/planning/insights?month=AAAA-MM` | GET compara estimativa, realizado, erro e versões salvas. POST guarda uma versão para o mês atual ou futuro. |
| POST | `/planning/simulate` | Aplica `purchase`, `recurring`, `consumption` ou `income_loss` a uma projeção pessoal, sem persistir. |
| GET | `/planning/household` | Projeta gastos compartilhados, cota pessoal e acertos por mês. O parâmetro opcional `own_income_cents` ajusta os rateios proporcionais pendentes na simulação. |
| POST | `/planning/assistant` | Recebe `{question}` e responde com números apurados pelo motor. |
| PUT | `/cards/{id}/schedule` | Ajusta `due_day` e `closing_day` nas faturas abertas e novas. |
| POST | `/cards/{id}/purchases` | Registra `{date, description, total_cents, installments, category_id}`. Envie `Idempotency-Key`. |
| PUT | `/financings/{id}/schedule` | Associa `first_due_date` e `account_id` ao contrato. Pagamentos posteriores passam a movimentar essa conta. |
| PUT | `/goals/{id}/plan` | Define `deadline` e `priority` de 0 a 10. |

A projeção soma a média das faturas fechadas de cada cartão ativo. `card_averages` informa a média mensal em centavos e quantas faturas recentes foram usadas, até três por cartão. A fatura do mês atual conta quando já fechou ou foi paga. Nos meses futuros, a média cobre somente a parte ainda em aberto para novos gastos, descontando o total já registrado. Uma fatura futura fechada mantém o total registrado. A diferença aparece como `invoice_estimate` no vencimento do cartão ou no último dia do mês quando o vencimento ainda não foi configurado.

A projeção aceita `estimates=1` para somar as estimativas líquidas dos valores realizados e compromissos já categorizados. O valor residual entra no último dia do mês. Quando há média de faturas, as estimativas por categoria usam o histórico de despesas fora do cartão para evitar dupla contagem. Provisões sem vínculo entram como despesas previstas. As vinculadas usam o lançamento pendente e deduzem a reserva uma única vez dentro da janela do orçamento. Os planos de metas distribuem a sobra mensal por prioridade e prazo. O campo `health` informa saldo em 90 dias quando o horizonte cobre a data e indicadores para o próximo mês.

A simulação recebe `starts_on`, `kind`, `total_cents` e `periods`. Aceita ainda `down_payment_cents`, `card_id`, `monthly_stress_cents`, `include_fuel` e `use_estimates`. Para consumo, `total_cents` é o preço por unidade e `quantity_thousandths` é a quantidade em milésimos. Por exemplo, 12,5 kWh são `12500`. Na perda de renda, `total_cents=0` zera os recebimentos no período. O Monte Carlo usa uma variação mensal uniforme limitada pelo valor informado.

Em recorrências, `adjusted_cents` e `adjusted_from` permitem programar um novo valor a partir de uma competência. Ocorrências já geradas preservam o valor registrado.

A revisão de fatura aceita também PDF textual com data, estabelecimento e valor positivo na mesma linha. A extração usa `pdftotext` no servidor. A confirmação aceita o campo multipart `categories`, um objeto JSON que relaciona o índice de uma linha da prévia à categoria de despesa escolhida. CSV e PDF usam a mesma conciliação.

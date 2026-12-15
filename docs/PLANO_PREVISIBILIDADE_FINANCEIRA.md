# Fynn — Plano de implementação da previsibilidade financeira

Permitir que cada pessoa veja quanto pode gastar até a próxima renda, quais obrigações já comprometem os próximos meses e como uma nova decisão afeta o caixa e as metas. A entrega inicial combina regras de negócio e as fontes que o Fynn já possui. A previsão estatística entra depois que houver dados suficientes para medir seu erro.

A lista de funcionalidades vem da conversa compartilhada. A divisão em entregas, os contratos de API e os critérios de aceite abaixo são propostas para o Fynn. [Previsibilidade de gastos — conversa compartilhada](https://chatgpt.com/share/6b209c0b-ad18-83e9-a84e-00d457bd07c6)

## Funcionalidades

| Entrega | Funcionalidade | O que acrescentar ao Fynn |
|---|---|---|
| 1 | Compromissos financeiros | Calendário de receitas e despesas conhecidas com valor, vencimento, periodicidade, responsável, término e reajuste informado. Cobrir recorrências, assinaturas, impostos, seguro e financiamentos. |
| 1 | Projeção de cartões | Faturas futuras por cartão e total por mês, com fechamento, vencimento, parcelas restantes e assinaturas no cartão. Reusar o fluxo de revisão CSV e tratar PDF na etapa indicada abaixo. |
| 1 | Provisões e despesas sazonais | Reservas virtuais para IPVA, IPTU, manutenção, viagens, seguro e outras despesas pontuais ou anuais, com valor-alvo, vencimento e contribuição planejada. |
| 1 | Fluxo de caixa futuro | Série diária e fechamento mensal para 3, 6 e 12 meses, com saldo mínimo, primeiro dia de saldo negativo e valores comprometidos. Os cenários chegam na entrega 3. |
| 1 e 3 | Orçamento dinâmico | Exibir saldo atual, compromissos até a próxima renda, reservas e metas, saldo livre, limite diário e saldo projetado em 90 dias. A entrega 3 acrescenta aportes futuros de metas. |
| 2 | Previsão de despesas variáveis | Estimativas por categoria com janela histórica, método, erro observado e indicação de histórico insuficiente. |
| 2 | Desvios e saúde financeira | Comparar previsto e realizado por categoria e acompanhar taxa de poupança, renda comprometida, custo de vida mínimo, liquidez, meses sem renda, crescimento das despesas e erro da previsão. |
| 3 | Simulador de decisões | Comparar compra à vista, parcelamento, financiamento, mensalidade e mudanças de renda com a projeção de referência. Incluir perda de renda e cenários otimista, realista e pessimista. |
| 3 | Previsão por consumo | Usar distância, rendimento e preço do combustível. Expandir para energia (kWh), água (m³), supermercado (quantidades e preços), manutenção veicular (quilometragem) e gás (intervalo entre trocas). |
| 3 | Metas na projeção | Calcular aporte necessário, data provável, efeito de antecipar a meta e risco de atraso. Permitir simular mudança de prioridades e redistribuição de aportes. |
| 3 | Projeções pessoal e familiar | Projetar rendas, despesas individuais e compartilhadas, cotas e acertos a pagar ou receber, respeitando o acesso a cada dado. Simular mudanças de renda e seu efeito no rateio futuro. |
| 4 | Análises avançadas e automação | Detecção de anomalias, Monte Carlo, categorização automática, extração de faturas PDF com revisão e, opcionalmente, assistente com LLM e bot do Telegram. |

## Base existente e pontos de integração

- [Recorrências](../backend/internal/app/recurring.go) geram despesas mensais mediante solicitação. Reusar a regra e o vínculo da ocorrência com o lançamento para projetar períodos futuros. Acrescentar frequência anual, data de término e reajuste efetivo a partir de uma data. Permitir cadastrar renda futura recorrente com data esperada de recebimento.
- [Faturas](../backend/internal/app/invoices.go) já têm parcelas, competência e vínculo com o pagamento. Estender a leitura para um intervalo e aproveitar as datas dos cartões. [Importação CSV](../backend/internal/app/csv_imports.go) já tem revisão e confirmação. Toda origem futura de importação deve passar pela mesma conciliação.
- [Financiamentos](../backend/internal/app/financings.go) acompanham total, parcelas e pagamentos. Acrescentar datas e conta de pagamento para formar um cronograma de caixa. Exigir confirmação da próxima data para os contratos antigos cujo vencimento seja desconhecido.
- [Combustível](../backend/internal/app/fuel.go) já guarda entradas de previsão por mês. Reusar o cálculo e usar o valor de consumo como fonte da categoria naquele período quando as entradas estiverem preenchidas.
- [Metas](../backend/internal/app/goals.go), [rateio](../backend/internal/app/sharing.go) e [acertos](../backend/internal/app/settlements.go) já têm registros próprios. Usar seus valores existentes antes de acrescentar aportes planejados e hipóteses de rateio.
- Concentrar leitura e cálculo no backend Go, junto de [relatórios](../backend/internal/app/reporting.go) e das [migrações SQLite](../backend/internal/store/store.go). Integrar o resumo à tela inicial e abrir uma área de planejamento a partir de [App.svelte](../frontend/src/App.svelte). Tipar as respostas em [types.ts](../frontend/src/lib/types.ts). A base desta análise é o código atual, pois o [status do projeto](STATUS.md) descreve um estágio anterior.

## Regras comuns do motor

- Representar separadamente lançamento realizado, compromisso conhecido, estimativa e evento hipotético. Cada evento projetado carrega origem, referência, data ou competência, centavos, categoria, escopo e premissa quando aplicável. Eventos com data estimada devem aparecer identificados no calendário.
- Calcular em centavos inteiros e usar as datas civis do fuso da casa. Agrupar saída de caixa pela data esperada de pagamento e despesa por competência. Distribuir os centavos restantes das parcelas por uma regra estável. A soma do cronograma precisa fechar com o valor contratado.
- Começar do saldo real das contas incluídas na data-base. Movimentos já pagos pertencem ao saldo inicial. Para o mesmo compromisso, uma ocorrência registrada prevalece sobre a projeção da regra. Cancelamento, pagamento ou substituição atualizam a projeção a partir da origem. Uma fatura entra no caixa pelo saldo a pagar, enquanto as parcelas entram no consumo pela competência. Transferências internas e acertos entre membros se compensam no consolidado quando as duas pontas estão no mesmo escopo.
- As estimativas variáveis representam o restante esperado de cada categoria e competência. Deduzir o realizado e os compromissos que já cobrem a mesma despesa. Quando uma fonte por consumo cobre o gasto, ela substitui a estimativa histórica correspondente. Manter a origem visível para conferir divergências.
- As reservas reduzem a disponibilidade enquanto o dinheiro estiver em contas incluídas. Quando um compromisso vinculado já consome uma parte reservada, deduzir essa parte uma única vez. Mostrar separadamente saldo projetado de caixa e saldo livre para consumo.
- Aplicar a visibilidade vigente a eventos, saldos, categorias, totais, previsões salvas e simulações. A visão da casa usa as fontes compartilhadas que o usuário pode consultar. Sinalizar cobertura parcial quando o escopo não inclui todos os saldos e rendas.

## Sequência de implementação

### Entrega 1 — Projeção determinística e orçamento dinâmico

A projeção pessoal está disponível em **Metas e planejamento**. A interface inclui agenda recorrente com reajuste, provisões, previsão por categoria, saúde financeira, simulador, metas e visão da casa. Cartões têm calendário de fechamento, vencimento e compras parceladas. Financiamentos podem ser vinculados a uma conta e a um cronograma. O assistente, a prévia de PDF textual e o webhook do Telegram estão disponíveis conforme a configuração descrita em [Operação](OPERACAO.md).

1. Acrescentar migrações incrementais para agenda, provisões e vínculos com as fontes existentes. Manter regras antigas mensais e preservar histórico. Projetar a agenda em leitura, incluindo contas vencidas em uma fila de pendências e sinalizando quando uma data de pagamento precisa ser informada.
2. Montar os eventos a partir de lançamentos, recorrências, cartões e financiamentos. Reusar a geração de ocorrências para determinar o dia no mês e a apuração de fatura para consolidar as parcelas. Somar entradas e saídas por dia e derivar fechamentos por mês, saldo mínimo e primeiro saldo negativo. Mostrar também o percentual da renda projetada já comprometida pelas obrigações de cada mês quando houver renda de referência positiva.
3. Permitir cadastrar uma provisão vinculada a uma obrigação. Calcular o aporte pelo valor restante dividido pelas oportunidades de aporte até o vencimento. Informar quanto já está reservado e quanto falta.
4. Propor `GET /api/v1/planning/forecast` com escopo e horizonte. Entregar calendário filtrável e resumo do orçamento. O saldo livre parte do saldo das contas incluídas e deduz os compromissos até a próxima renda e a parte das reservas que ainda não foi descontada por esses compromissos. Exibir a data de corte e dividir o valor livre positivo pelos dias de consumo até a renda, arredondando para baixo. Sem uma próxima renda conhecida, mostrar os compromissos e informar a ausência de data para o limite diário.

**Aceite.** Em uma projeção de 12 meses, uma cobrança anual aparece uma vez, uma fatura paga aparece no saldo histórico uma vez e um financiamento antigo com data desconhecida pede complemento. O usuário consegue abrir o primeiro dia de saldo negativo e identificar as obrigações que o provocaram. O saldo livre e o limite diário podem ser reconstituídos pelos valores mostrados na tela.

### Entrega 2 — Estimativas por categoria e comparação com o realizado

1. Preparar séries mensais de categorias com a mesma base de competência do realizado, usando meses completos. Distinguir mês sem consumo de mês com dados incompletos. Começar com orçamento manual para histórico escasso e avaliar média simples, média móvel, média ponderada e mediana conforme a cobertura. Comparar tendência linear e suavização exponencial com histórico maior. Avaliar sazonalidade e Holt-Winters quando houver ciclos suficientes para treino e validação. Usar como referência 3 a 6 meses para médias recentes, 6 a 12 para tendências, 12 a 24 para investigar sazonalidade e 24 ou mais para avaliar modelos mais complexos. A cobertura e a qualidade determinam quais métodos entram na comparação.
2. Testar modelos com cortes cronológicos sucessivos, usando apenas os dados disponíveis até cada corte. Medir erro absoluto médio em centavos e escolher por categoria e horizonte quando houver amostra suficiente. Guardar em SQLite a versão da previsão, data-base, horizonte, método e parâmetros para comparação posterior.
3. Mostrar previsto, realizado e diferença em centavos e percentual por categoria. Quando o previsto for zero, exibir a diferença absoluta e deixar o percentual indisponível. Derivar os indicadores financeiros com período e base explícitos. Por exemplo, estimar meses sem renda com saldo líquido acessível dividido pelo gasto essencial mensal quando o gasto de referência for positivo.

**Aceite.** A mesma versão da previsão pode ser comparada com meses posteriores mesmo após mudar o modelo. O histórico de validação fica fora do treino de cada corte. Dados escassos resultam em estimativa manual identificada ou em ausência de previsão, sem apresentar zeros como se fossem previsões confiáveis.

### Entrega 3 — Simulações, consumo, metas e visão familiar

1. Propor `POST /api/v1/planning/simulate` para aplicar alterações temporárias ao motor de caixa. Receber valor, data, forma de pagamento, entrada, parcelas e total financiado ou juros conforme a modalidade. Considerar fechamento e vencimento do cartão, fim de parcelamentos atuais e, para mensalidades, periodicidade e término. Retornar a diferença mensal de saldo livre e saldo final, o primeiro déficit, o comprometimento da renda e as metas afetadas. A simulação roda sem gravar lançamentos.
2. Usar a própria projeção como base realista e permitir ajustar despesas variáveis, renda e imprevistos nos cenários otimista e pessimista. Mostrar as premissas, permitir simular perda temporária de renda e recalcular a data provável de recuperação de caixa.
3. Integrar combustível primeiro, com edição de distância, rendimento e preço. Adicionar outras fontes de consumo conforme seus dados estiverem disponíveis. Traduzir metas em aportes planejados por prioridade e vencimento. Mostrar a contribuição necessária por período, a data provável e o efeito de antecipar uma meta.
4. Incorporar rateio e acertos às projeções pessoal e familiar. Recalcular somente as cotas futuras afetadas no cenário de mudança de renda. Mostrar responsabilidade e desembolso por pessoa. Projetar um recebimento de acerto no caixa pessoal quando houver data prevista explícita e eliminar a transferência interna da visão consolidada.

**Aceite.** Uma compra em 12 parcelas gera 12 vencimentos e conserva o total em centavos, inclusive quando a primeira parcela passa à fatura seguinte. Um cenário de perda de renda altera os meses futuros e mostra as metas afetadas. O fluxo base permanece disponível para comparação e os dados privados continuam inacessíveis à outra pessoa.

### Entrega 4 — Análises avançadas, importação e assistente

1. Detectar anomalias em séries com cobertura suficiente e mostrar o valor observado e a referência usada. Avaliar previsões multivariadas e Monte Carlo quando o histórico permitir medir a qualidade dos resultados. Usar os cenários da entrega 3 para comparar a utilidade da estimativa probabilística de saldo negativo.
2. Sugerir categorias a partir de regras e correções existentes. Avaliar NLP ou aprendizado de máquina quando houver transações revisadas suficientes. Passar a extração de PDF por uma prévia conciliada com CSV, compras e pagamentos já registrados. Começar com extração de texto dos formatos priorizados e avaliar OCR para arquivos digitalizados.
3. Se adotados LLM e Telegram, oferecer consultas autorizadas a projeção, simulação, autonomia de caixa e tendência de gastos. O backend calcula os valores e aplica os mesmos controles de acesso da interface. O assistente interpreta o pedido e explica os resultados calculados.

**Aceite.** Reimportar uma fatura já conciliada mantém os totais. Sugestões de categoria podem ser corrigidas antes da confirmação. Uma consulta via assistente retorna os mesmos valores que a interface do Fynn para o mesmo período, escopo e premissas.

## Verificação para cada entrega

- Exercitar Go e SQLite com banco novo e atualização de uma cópia de teste do esquema atual. Cobrir centavos, fevereiro, dia 31, fechamento de cartão, fim de regra, cancelamento, pagamento, renegociação de datas e duplicidade entre origens.
- Repetir casos relevantes com duas pessoas e testar acesso a fontes privadas por leitura direta, agregados, previsões armazenadas e simulações. Conferir que o resultado da casa reflete a cobertura real das fontes.
- Executar `make test` e `make build` durante a implementação. Verificar em desktop e celular o resumo, o calendário e os estados sem histórico, sem renda conhecida e com saldo negativo. Atualizar o [contrato da API](API.md) conforme cada entrega entrar no código.

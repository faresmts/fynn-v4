<script lang="ts">
  import MonthlyChart from './ui/MonthlyChart.svelte';
  import type { CashForecast } from './types';

  let { api, money, cents, dashboard, monthLabel }: {
    api: <T>(path: string, method?: string, body?: unknown) => Promise<T>;
    money: (value: number) => string;
    cents: (value: string) => number;
    dashboard: object | null;
    monthLabel: (month: string) => string;
  } = $props();

  let horizon = $state(3);
  let forecast = $state<CashForecast | null>(null);
  let error = $state('');
  let selectedMonth = $state('');
  let purchase = $state('');
  let installmentPurchase = $state(false);
  let installments = $state<number | undefined>(2);
  let simulation = $state<{amount: number; periods: number} | null>(null);
  let simulationError = $state('');
  const periods = $derived(forecast?.months ?? []);
  const chartPeriods = $derived.by(() => {
    const actual = forecast?.month_to_date;
    return periods.map(period => {
      const monthToDate = actual?.date === period.date ? actual : undefined;
      return {
        label: monthLabel(period.date),
        income: monthToDate?.income_cents ?? period.income_cents - (period.expected_settlement_cents ?? 0),
        repass: monthToDate ? undefined : period.expected_settlement_cents,
        expense: monthToDate?.expense_cents ?? period.expense_cents,
        balance: monthToDate?.balance_cents ?? period.balance_cents,
        projected: !monthToDate,
      };
    });
  });
  const expenses = $derived(forecast?.events?.filter(event =>
    event.kind === 'expense' && event.cash_date?.slice(0, 7) === selectedMonth
  ) ?? []);
  const sourceLabels: Record<string, string> = {
    transaction: 'Lançamento', recurring: 'Recorrência', invoice: 'Fatura',
    financing: 'Financiamento', card_installment: 'Parcela do cartão', card_subscription: 'Assinatura do cartão',
  };

  $effect(() => {
    if (!dashboard) return;
    const months = horizon;
    let current = true;
    error = '';
    forecast = null;
    api<CashForecast>(`/planning/projection?months=${months}`).then(data => {
      if (!current) return;
      forecast = data;
      if (!data.months.some(period => period.date === selectedMonth)) selectedMonth = data.as_of.slice(0, 7);
    }).catch(e => { if (current) error = (e as Error).message; });
    return () => { current = false; };
  });

  function simulate() {
    let amount: number;
    try { amount = cents(purchase); }
    catch (e) { simulationError = (e as Error).message; return; }
    const periods = installmentPurchase ? installments ?? 0 : 1;
    if (!Number.isSafeInteger(amount) || amount <= 0 || !Number.isInteger(periods) || periods < 1 || periods > 60 ||
      !Number.isSafeInteger(amount * periods)) {
      simulationError = 'Confira o valor e a quantidade de parcelas.';
      return;
    }
    simulationError = '';
    simulation = { amount, periods };
  }
</script>

<section class="panel projection">
  <div class="panel-heading">
    <h2>Projeção de caixa pessoal</h2>
    <label>Horizonte<select bind:value={horizon}>
      <option value={3}>3 meses</option><option value={6}>6 meses</option><option value={12}>12 meses</option>
    </select></label>
  </div>
  {#if error}<p class="form-error" role="alert">{error}</p>
  {:else if forecast}
    <dl class="projection-totals">
      <div><dt>Saldo atual</dt><dd>{money(forecast.opening_cents)}</dd></div>
      <div><dt>Saídas previstas para este mês</dt><dd>{money(periods[0]?.expense_cents ?? 0)}</dd></div>
      <div><dt>Saldo projetado em {horizon} meses</dt><dd>{money(periods.at(-1)?.balance_cents ?? forecast.opening_cents)}</dd></div>
    </dl>
    {#if forecast.received_settlements_cents}
      <p class="form-hint">Acertos recebidos neste mês e já incluídos no saldo atual: {money(forecast.received_settlements_cents)}.</p>
    {/if}
    <MonthlyChart periods={chartPeriods} {money} />
    {#if chartPeriods.some(period => period.repass)}
      <p class="form-hint">Os repasses previstos entram no saldo projetado no último dia do mês. A previsão desconta os acertos já registrados para a competência.</p>
    {/if}
    {#if forecast.shared_income_missing}<p class="form-hint">Confirme as rendas de referência para estimar o repasse de contas compartilhadas sem rateio definido.</p>{/if}
    {#if forecast.unscheduled_financings?.length}<p class="form-hint">Informe o primeiro vencimento em Financiamentos para projetar {forecast.unscheduled_financings.join(', ')}.</p>{/if}

    <div class="panel-heading expense-heading">
      <h2>Gastos previstos</h2>
      <label>Mês<select bind:value={selectedMonth}>
        {#each periods as period (period.date)}<option value={period.date}>{monthLabel(period.date)}</option>{/each}
      </select></label>
    </div>
    <div class="projection-table">
      <table>
        <thead><tr><th>Vencimento</th><th>Gasto</th><th>Origem</th><th class="right">Saída da conta</th></tr></thead>
        <tbody>
          {#each expenses as expense}
            <tr><td>{expense.due_date.split('-').reverse().join('/')}</td><td>{expense.description}</td>
              <td>{sourceLabels[expense.source] ?? expense.source}</td><td class="right">{money(expense.amount_cents)}
              {#if expense.personal_share_cents !== undefined && expense.personal_share_cents !== expense.amount_cents}
                <small>Sua parte: {money(expense.personal_share_cents)}</small>
              {/if}</td></tr>
          {:else}<tr><td colspan="4">Nenhum gasto previsto neste mês.</td></tr>{/each}
        </tbody>
      </table>
    </div>
    {#if forecast.goal_plans?.length}
      <h3 class="expense-heading">Projeção das metas</h3>
      <ul class="forecast-goals">
        {#each forecast.goal_plans as goal (goal.id)}
          <li><strong>{goal.name}</strong> · Faltam {money(goal.remaining_cents)}
            {#if goal.remaining_cents > 0}
              · Aporte mensal {money(goal.monthly_cents)} · {goal.expected_month ? `Conclusão prevista em ${monthLabel(goal.expected_month)}` : 'Sem conclusão prevista no horizonte'}
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  {:else}<p>Calculando a projeção…</p>{/if}
</section>

{#if forecast}
<section class="panel projection">
  <div class="panel-heading"><h2>Simulador de compras</h2></div>
  <p>A compra começa no próximo mês da projeção.</p>
  <form class="simulation-form" onsubmit={(event) => { event.preventDefault(); simulate(); }}>
    <label>Pagamento<select bind:value={installmentPurchase}><option value={false}>À vista</option><option value={true}>Parcelado</option></select></label>
    <label>{installmentPurchase ? 'Valor da parcela (R$)' : 'Valor da compra (R$)'}<input bind:value={purchase} required inputmode="decimal" /></label>
    {#if installmentPurchase}<label>Quantidade de parcelas<input type="number" required min="2" max="60" bind:value={installments} /></label>{/if}
    <button class="primary">Simular compra</button>
  </form>
  {#if simulationError}<p class="form-error" role="alert">{simulationError}</p>{/if}
  {#if simulation}
    {@const scenario = simulation}
    <div class="projection-table">
      <table>
        <thead><tr><th>Mês</th><th class="right">Gasto da compra</th><th class="right">Saldo previsto</th><th class="right">Saldo com a compra</th></tr></thead>
        <tbody>{#each periods.slice(1) as period, index (period.date)}
          <tr><td>{monthLabel(period.date)}</td>
          <td class="right">{money(index < scenario.periods ? scenario.amount : 0)}</td>
          <td class="right">{money(period.balance_cents)}</td>
          <td class="right">{money(period.balance_cents - Math.min(index + 1, scenario.periods) * scenario.amount)}</td></tr>
        {/each}</tbody>
      </table>
    </div>
    {#if scenario.periods > horizon}<p class="form-hint">Após o horizonte, ainda restam {scenario.periods - horizon} parcelas ({money((scenario.periods - horizon) * scenario.amount)}).</p>{/if}
  {/if}
</section>
{/if}

<style>
  .projection { margin-bottom: 1rem; }
  .projection-totals, .simulation-form { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%, 170px),1fr)); gap: 12px; align-items: end; margin: 1rem 0; }
  .projection-totals > div { background: var(--surface-muted); border-radius: 10px; padding: 12px; }
  dt { color: var(--muted); }
  dd { margin: 4px 0 0; font-weight: 700; }
  .expense-heading { margin-top: 1.5rem; }
  .projection-table { overflow: auto; border: 1px solid var(--line); border-radius: 10px; }
  table { width: 100%; border-collapse: collapse; }
  th, td { padding: 10px; text-align: left; border-bottom: 1px solid var(--line); }
  th { background: var(--surface-muted); }
  tbody tr:nth-child(even) { background: color-mix(in srgb,var(--surface-muted) 55%,transparent); }
  tbody tr:hover { background: var(--accent-soft); }
  .right { text-align: right; white-space: nowrap; }
  .forecast-goals { padding-left: 1.25rem; }
</style>

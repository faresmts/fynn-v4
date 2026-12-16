<script lang="ts">
  import type { CashForecast, Provision } from './types';

  let { api, money, cents, dashboard, hidden, monthLabel }: {
    api: <T>(path: string, method?: string, body?: unknown) => Promise<T>;
    money: (value: number) => string;
    cents: (input: string) => number;
    dashboard: object | null;
    hidden: boolean;
    monthLabel: (month: string) => string;
  } = $props();

  let horizon = $state(12);
  let estimates = $state(false);
  let selectedMonth = $state('');
  let forecast = $state<CashForecast | null>(null);
  let error = $state('');
  let retry = $state(0);
  let editing = $state(false);
  let provisionError = $state('');
  let saving = $state(false);
  let provisionID = $state(0), name = $state(''), target = $state(''), reserved = $state('0'), due = $state(''), linked = $state(0);
  const sourceLabels = { transaction: 'Lançamento', recurring: 'Recorrência', invoice: 'Fatura', financing: 'Financiamento', provision: 'Provisão', estimate: 'Estimativa de categoria', invoice_estimate: 'Complemento estimado da fatura' };
  const cardAverage = $derived(forecast?.card_averages?.reduce((total, card) => total + card.monthly_cents, 0) ?? 0);
  const dateLabel = (date: string) => date.split('-').reverse().join('/');
  const events = $derived(forecast?.events.filter(event =>
    (event.cash_date ?? forecast?.as_of)?.slice(0, 7) === selectedMonth
  ) ?? []);
  const days = $derived(forecast?.days.filter(day => day.date.slice(0, 7) === selectedMonth) ?? []);
  const linkable = $derived(forecast?.provision_expenses ?? []);

  function editProvision(provision?: Provision) {
    editing = true;
    provisionError = '';
    provisionID = provision?.id ?? 0;
    name = provision?.name ?? '';
    target = provision ? (provision.target_cents / 100).toFixed(2).replace('.', ',') : '';
    reserved = provision ? (provision.reserved_cents / 100).toFixed(2).replace('.', ',') : '0';
    due = provision?.due_date ?? forecast?.as_of ?? '';
    linked = provision?.transaction_id ?? 0;
  }

  async function saveProvision() {
    if (saving) return;
    saving = true;
    provisionError = '';
    try {
      await api('/planning/provisions', 'PUT', {
        id: provisionID, name, target_cents: cents(target), reserved_cents: cents(reserved),
        due_date: due, transaction_id: linked,
      });
      editing = false;
      retry++;
    } catch (e) {
      provisionError = (e as Error).message;
    } finally {
      saving = false;
    }
  }

  $effect(() => {
    if (!dashboard) return;
    const months = horizon;
    const includeEstimates = estimates;
    void retry;
    let current = true;
    forecast = null;
    error = '';
    api<CashForecast>(`/planning/forecast?months=${months}&estimates=${includeEstimates ? 1 : 0}`).then(data => {
      if (!current) return;
      forecast = data;
      if (!data.months.some(period => period.date === selectedMonth)) {
        selectedMonth = data.months[0]?.date ?? '';
      }
    }).catch((reason: Error) => {
      if (current) error = reason.message;
    });
    return () => { current = false; };
  });
</script>

<section class="panel forecast">
  <div class="panel-heading">
    <h2>Projeção de caixa pessoal</h2>
    <div class="forecast-controls">
      <label>Horizonte
        <select bind:value={horizon}>
          <option value={3}>3 meses</option>
          <option value={6}>6 meses</option>
          <option value={12}>12 meses</option>
        </select>
      </label>
      <label class="estimate-toggle">
        <input type="checkbox" bind:checked={estimates} />
        <span>Incluir estimativas por categoria</span>
      </label>
    </div>
  </div>
  {#if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => retry++}>Tentar novamente</button>
  {:else if forecast}
    <p>A projeção parte do saldo atual e começa no mês que vem.</p>
    {#if forecast.shared_income_missing}
      <p class="form-error">Confirme as rendas do mês atual em Nossa casa para incluir as recorrências compartilhadas sem rateio.</p>
    {/if}
    <dl class="figures">
      <div><dt>Saldo atual</dt><dd>{money(forecast.opening_cents)}</dd></div>
      <div><dt>Saídas previstas até {dateLabel(forecast.budget_through)}</dt><dd>{money(forecast.committed_cents)}</dd></div>
      <div><dt>Reservas além dos compromissos</dt><dd>{money(forecast.reserved_cents)}</dd></div>
      <div><dt>Saldo livre até {dateLabel(forecast.budget_through)}</dt><dd>{money(forecast.available_cents)}</dd></div>
      {#if forecast.daily_limit_cents !== null}
        <div><dt>Limite diário até a próxima renda</dt><dd>{money(forecast.daily_limit_cents)}</dd></div>
      {/if}
      {#if forecast.health.ninety_day_balance_cents !== null}
        <div><dt>Saldo projetado em 90 dias</dt><dd>{money(forecast.health.ninety_day_balance_cents)}</dd></div>
      {/if}
    </dl>
    {#if forecast.card_averages?.length}
      <details>
        <summary>Média mensal das faturas · {money(cardAverage)}</summary>
        <p>A projeção usa até três faturas fechadas por cartão e completa somente a parte da média que ainda não aparece nas faturas futuras.</p>
        <ul>
          {#each forecast.card_averages as card (card.card_id)}
            <li><span>{card.name}<small>{card.sample_months} {card.sample_months === 1 ? 'fatura usada' : 'faturas usadas'}</small></span><strong>{money(card.monthly_cents)}</strong></li>
          {/each}
        </ul>
      </details>
    {/if}
    <details>
      <summary>Indicadores para o próximo mês</summary>
      <dl class="figures">
        <div><dt>Compromissos conhecidos</dt><dd>{money(forecast.health.next_month_known_commitments_cents)}</dd></div>
        {#if forecast.health.commitment_bps !== null && !hidden}
          <div><dt>Renda comprometida</dt><dd>{(forecast.health.commitment_bps / 100).toLocaleString('pt-BR')}%</dd></div>
        {/if}
        {#if forecast.health.savings_bps !== null && !hidden}
          <div><dt>Taxa de poupança projetada</dt><dd>{(forecast.health.savings_bps / 100).toLocaleString('pt-BR')}%</dd></div>
        {/if}
        {#if forecast.health.runway_tenths !== null && !hidden}
          <div><dt>Meses de caixa para compromissos conhecidos</dt><dd>{(forecast.health.runway_tenths / 10).toLocaleString('pt-BR')}</dd></div>
        {/if}
      </dl>
    </details>
    {#if !forecast.next_income_date}
      <p>Sem renda futura programada, o saldo livre considera os compromissos até {dateLabel(forecast.budget_through)}.</p>
    {/if}
    {#if forecast.unscheduled_financings.length}
      <p>Informe o primeiro vencimento em Financiamentos para incluir {forecast.unscheduled_financings.join(', ')} no calendário.</p>
    {/if}
    {#if forecast.goal_plans.length}
      <div class="calendar">
        <h3>Metas no fluxo de caixa</h3>
        {#each forecast.goal_plans as goal (goal.id)}
          <p><strong>{goal.name}</strong> · {money(goal.monthly_cents)} por mês
            {#if goal.remaining_cents === 0} · Concluída
            {:else if goal.expected_month} · Conclusão prevista em {monthLabel(goal.expected_month)}
            {:else} · Sem conclusão prevista no horizonte{/if}
          </p>
        {/each}
      </div>
    {/if}
    {#if forecast.first_negative_date && !hidden}
      <p>Primeiro saldo negativo em {dateLabel(forecast.first_negative_date)}. Menor saldo no período: {money(forecast.minimum_cents)}.</p>
    {/if}
    <div class="table-wrap">
      <table>
        <caption>Fluxo de caixa mensal</caption>
        <thead><tr><th scope="col">Mês</th><th scope="col">Entradas</th><th scope="col">Saídas</th><th scope="col">Saldo</th></tr></thead>
        <tbody>
          <tr>
            <th scope="row">{monthLabel(forecast.month_to_date.date)}<small>Realizado até {dateLabel(forecast.as_of)}</small></th>
            <td>{money(forecast.month_to_date.income_cents)}</td>
            <td>{money(forecast.month_to_date.expense_cents)}</td>
            <td>{money(forecast.month_to_date.balance_cents)}<small>Saldo atual</small></td>
          </tr>
          {#each forecast.months as period (period.date)}
            <tr>
              <th scope="row">
                {monthLabel(period.date)}
                <small>Projeção</small>
              </th>
              <td>{money(period.income_cents)}</td>
              <td>{money(period.expense_cents)}</td>
              <td>{money(period.balance_cents)}<small>Saldo previsto no fechamento</small></td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <div class="calendar">
      <div class="panel-heading">
        <h3>Provisões</h3>
        <button class="secondary" type="button" onclick={() => editProvision()}>Nova provisão</button>
      </div>
      {#each forecast.provisions as provision (provision.id)}
        <div class="provision">
          <div><strong>{provision.name}</strong><small>{dateLabel(provision.due_date)} · {money(provision.reserved_cents)} de {money(provision.target_cents)} reservado · {money(provision.monthly_cents)} por mês</small></div>
          <button class="secondary" type="button" onclick={() => editProvision(provision)}>Editar</button>
        </div>
      {/each}
      {#if editing}
        <form class="provision-form" onsubmit={(event) => { event.preventDefault(); void saveProvision(); }}>
          <label>Nome<input bind:value={name} maxlength="100" required /></label>
          <label>Valor-alvo (R$)<input bind:value={target} inputmode="decimal" required /></label>
          <label>Já reservado nestas contas (R$)<input bind:value={reserved} inputmode="decimal" required /></label>
          <label>Vencimento<input type="date" bind:value={due} required /></label>
          <label>Despesa vinculada
            <select bind:value={linked} onchange={() => { due = linkable.find(event => event.source_id === linked)?.due_date ?? due; }}>
              <option value={0}>Criar compromisso previsto</option>
              {#each linkable as event (event.source_id)}
                <option value={event.source_id}>{event.description} · {dateLabel(event.due_date)}</option>
              {/each}
            </select>
          </label>
          <div><button class="primary" disabled={saving}>Salvar provisão</button>
            <button class="secondary" type="button" disabled={saving} onclick={() => editing = false}>Cancelar</button></div>
        </form>
        {#if provisionError}<p role="alert">{provisionError}</p>{/if}
      {/if}
    </div>
    <div class="calendar">
      <label>Compromissos do mês
        <select bind:value={selectedMonth}>
          {#each forecast.months as period (period.date)}
            <option value={period.date}>{monthLabel(period.date)}</option>
          {/each}
        </select>
      </label>
      {#if events.length}
        <ul>
          {#each events as event (`${event.source}-${event.source_id}-${event.due_date}`)}
            <li>
              <div>
                <strong>{event.description}</strong>
                <small>
                  {sourceLabels[event.source]} · {dateLabel(event.due_date)}
                  {#if event.full_amount_cents !== undefined} · Sua cota · Total da casa: {money(event.full_amount_cents)}{/if}
                  {#if !event.cash_date} · A confirmar{:else if event.cash_date !== event.due_date} · Vencido{/if}
                </small>
              </div>
              <span>{money(event.kind === 'expense' ? -event.amount_cents : event.amount_cents)}</span>
            </li>
          {/each}
        </ul>
      {:else}
        <p>Nenhum compromisso para o mês selecionado.</p>
      {/if}
      <details>
        <summary>Saldo diário do mês</summary>
        <div class="table-wrap">
          <table>
            <thead><tr><th scope="col">Dia</th><th scope="col">Entradas</th><th scope="col">Saídas</th><th scope="col">Saldo final</th></tr></thead>
            <tbody>
              {#each days as day (day.date)}
                <tr><th scope="row">{dateLabel(day.date)}</th><td>{money(day.income_cents)}</td><td>{money(day.expense_cents)}</td><td>{money(day.balance_cents)}</td></tr>
              {/each}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  {:else}
    <p role="status">Calculando a projeção…</p>
  {/if}
</section>

<style>
  .forecast { margin-block: 20px; }
  .panel-heading { flex-wrap: wrap; gap: 12px; }
  .figures {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 185px), 1fr));
    gap: 16px;
    margin-block: 16px;
  }
  dt, small { color: var(--muted); }
  dd { margin: 4px 0 0; font-size: 1.25rem; font-weight: 600; }
  caption { text-align: left; font-weight: 600; padding-block: 12px; }
  .calendar { margin-top: 20px; }
  .calendar label { display: inline-grid; }
  .forecast-controls { display: flex; flex-wrap: wrap; align-items: end; gap: 8px 20px; }
  .estimate-toggle {
    display: inline-flex;
    flex-direction: row;
    align-items: center;
    min-height: 40px;
    cursor: pointer;
  }
  .estimate-toggle input { width: 16px; height: 16px; flex: none; margin: 0; accent-color: var(--accent); }
  .provision { display: flex; justify-content: space-between; gap: 12px; margin-block: 12px; }
  .provision-form { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 180px), 1fr)); gap: 12px; align-items: end; }
  ul { padding: 0; list-style: none; }
  li { display: flex; justify-content: space-between; gap: 12px; padding-block: 8px; }
  small { display: block; }
</style>

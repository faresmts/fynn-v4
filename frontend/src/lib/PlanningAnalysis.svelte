<script lang="ts">
  import type { PlannedGoal } from './types';
  type CategoryEstimate = {
    category_id: number; category: string; method: string; samples: number;
    predicted_cents: number; mae_cents: number; actual_cents: number; anomaly: boolean;
  };
  type Snapshot = {id?: number; as_of: string; month: string; categories: CategoryEstimate[]};
  type Insights = {current: Snapshot; saved: Snapshot[]};
  type Simulation = {
    months: {month: string; base_cents: number; realistic_cents: number; optimistic_cents: number; pessimistic_cents: number; risk_bps: number | null}[];
    first_negative_date?: string; minimum_cents: number; available_cents: number;
    baseline_available_cents: number; beyond_horizon_cents: number;
    goal_plans: PlannedGoal[];
  };
  type HouseholdPeriod = {
    month: string; reference_income_cents: number; pending_cents: number; own_share_cents: number;
    adjusted_share_cents: number | null; net_settlement_cents: number; all_confirmed: boolean;
  };
  let {api, money, cents, monthLabel, dateToday, cards, hidden}: {
    api: <T>(path: string, method?: string, body?: unknown) => Promise<T>;
    money: (n: number) => string;
    cents: (input: string) => number;
    monthLabel: (month: string) => string;
    dateToday: string;
    cards: {id: number; name: string; due_day: number; closing_day: number}[];
    hidden: boolean;
  } = $props();
  let insightsMonth = $state('');
  let insights = $state<Insights | null>(null);
  let insightError = $state('');
  let saving = $state(false), loading = $state(false), savedID = $state(0);
  let selected = $derived(insights?.saved.find(item => item.id === savedID) ?? insights?.current);
  let kind = $state('purchase'), starts = $state(''), purchases = $state(''), upfront = $state('0');
  let periods = $state<number | undefined>(1);
  let card = $state(0), stress = $state('0'), fuel = $state(false);
  let includeEstimates = $state(false), quantity = $state('');
  let simulation = $state<Simulation | null>(null);
  let simulating = $state(false), simulationError = $state('');
  let household = $state<HouseholdPeriod[] | null>(null), householdIncome = $state(''), householdError = $state('');
  let loadingHousehold = $state(false);
  let question = $state(''), answer = $state(''), assistantError = $state(''), asking = $state(false);
  const dateLabel = (date: string) => date.split('-').reverse().join('/');

  async function loadHousehold() {
    if (loadingHousehold) return;
    householdError = '';
    loadingHousehold = true;
    try {
      const query = householdIncome.trim() ? '?own_income_cents=' + cents(householdIncome) : '';
      household = await api<HouseholdPeriod[]>('/planning/household' + query);
    } catch (e) { householdError = (e as Error).message; }
    finally { loadingHousehold = false; }
  }

  async function ask() {
    if (asking) return;
    asking = true;
    answer = assistantError = '';
    try {
      answer = (await api<{answer: string}>('/planning/assistant', 'POST', {question})).answer;
    } catch (e) { assistantError = (e as Error).message; }
    finally { asking = false; }
  }

  async function loadInsights(save = false) {
    if (saving || loading) return;
    const selection = insightsMonth || dateToday.slice(0,7);
    const query = '/planning/insights?month=' + selection;
    insightError = '';
    if (save) saving = true;
    else loading = true;
    try {
      const version = save ? await api<Snapshot>(query, 'POST') : null;
      insights = await api<Insights>(query);
      savedID = version?.id ?? 0;
    } catch (e) { insightError = (e as Error).message; }
    finally { saving = false; loading = false; }
  }

  async function simulate() {
    if (simulating) return;
    simulating = true;
    simulationError = '';
    simulation = null;
    try {
      let units = 0;
      if (kind === 'consumption') {
        const value = quantity.trim().replace(',', '.');
        if (!/^\d+(?:\.\d{1,3})?$/.test(value)) throw Error('Informe a quantidade com até três casas decimais.');
        units = Math.round(Number(value) * 1000);
      }
      simulation = await api<Simulation>('/planning/simulate', 'POST', {
        kind, starts_on: starts || dateToday, total_cents: cents(purchases || '0'),
        down_payment_cents: kind === 'purchase' ? cents(upfront || '0') : 0, periods,
        card_id: kind === 'purchase' ? card : 0,
        monthly_stress_cents: cents(stress || '0'), include_fuel: fuel,
        use_estimates: includeEstimates, quantity_thousandths: units,
      });
    } catch (e) { simulationError = (e as Error).message; }
    finally { simulating = false; }
  }
</script>

<section class="panel analysis-panel">
  <h2>Previsão por categoria</h2>
  <form class="controls" onsubmit={(event) => { event.preventDefault(); void loadInsights(); }}>
    <label>Mês
      <input type="month" value={insightsMonth || dateToday.slice(0,7)} onchange={(event) => { insightsMonth = event.currentTarget.value; insights = null; }} required />
    </label>
    <button class="primary" disabled={loading || saving}>{loading ? 'Calculando…' : 'Calcular previsão'}</button>
    {#if insights && insights.current.month >= dateToday.slice(0,7)}
      <button type="button" class="secondary" disabled={loading || saving} onclick={() => void loadInsights(true)}>Salvar versão</button>
    {/if}
  </form>
  {#if insightError}<p role="alert">{insightError}</p>{/if}
  {#if insights && selected}
    {#if insights.saved.length}
      <label>Versão da previsão
        <select bind:value={savedID}>
          <option value={0}>Cálculo atual</option>
          {#each insights.saved as version (version.id)}
            <option value={version.id}>Versão {version.id} · {dateLabel(version.as_of)}</option>
          {/each}
        </select>
      </label>
    {/if}
    <div class="table-wrap">
      <table>
        <thead><tr><th>Categoria</th><th>Método</th><th>Previsto</th><th>Realizado</th><th>Desvio</th><th>Erro médio</th></tr></thead>
        <tbody>
          {#each selected.categories as estimate (estimate.category_id)}
            <tr>
              <th scope="row">{estimate.category}</th>
              <td>{estimate.method ? estimate.method + ' · ' + estimate.samples + ' meses' : 'Histórico insuficiente'}</td>
              <td>{estimate.method ? money(estimate.predicted_cents) : '—'}</td>
              <td>{money(estimate.actual_cents)}</td>
              <td>{estimate.method ? money(estimate.actual_cents - estimate.predicted_cents) : '—'}{estimate.anomaly && !hidden ? ' · Acima do padrão' : ''}</td>
              <td>{estimate.method ? money(estimate.mae_cents) : '—'}</td>
            </tr>
          {:else}
            <tr><td colspan="6">Nenhuma despesa categorizada no período analisado.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

<section class="panel analysis-panel">
  <h2>Assistente financeiro</h2>
  <form class="controls" onsubmit={(event) => { event.preventDefault(); void ask(); }}>
    <label>Pergunta<input bind:value={question} maxlength="400" placeholder="Ex.: Quanto tenho de saldo livre?" required /></label>
    <button class="primary" disabled={asking}>{asking ? 'Consultando…' : 'Perguntar'}</button>
  </form>
  {#if assistantError}<p role="alert">{assistantError}</p>{/if}
  {#if answer}<p role="status">{hidden ? 'Resposta disponível quando os valores estiverem visíveis.' : answer}</p>{/if}
</section>

<section class="panel analysis-panel">
  <h2>Simulador financeiro</h2>
  <form class="controls" onsubmit={(event) => { event.preventDefault(); void simulate(); }}>
    <label>Decisão
      <select bind:value={kind}><option value="purchase">Compra ou financiamento</option><option value="recurring">Mensalidade</option><option value="consumption">Despesa por consumo</option><option value="income_loss">Redução ou perda de renda</option></select>
    </label>
    <label>Data inicial<input type="date" value={starts || dateToday} min={dateToday} onchange={(event) => starts = event.currentTarget.value} required /></label>
    <label>{kind === 'purchase' ? 'Valor total com juros (R$)' : kind === 'recurring' ? 'Mensalidade (R$)' : kind === 'consumption' ? 'Tarifa por unidade (R$)' : 'Redução por recebimento (R$)'}
      <input bind:value={purchases} inputmode="decimal" placeholder={kind === 'income_loss' ? '0 para perda total' : '0,00'} required={kind !== 'income_loss'} />
    </label>
    <label>{kind === 'purchase' ? 'Parcelas' : 'Meses'}<input type="number" min="1" max="60" required bind:value={periods} /></label>
    {#if kind === 'consumption'}
      <label>Unidades por mês<input bind:value={quantity} inputmode="decimal" placeholder="Ex.: kWh, m³ ou itens" required /></label>
    {/if}
    {#if kind === 'purchase'}
      <label>Entrada (R$)<input bind:value={upfront} inputmode="decimal" /></label>
      <label>Cartão
        <select bind:value={card}>
          <option value={0}>Sem cartão</option>
          {#each cards.filter(item => item.due_day && item.closing_day) as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
        </select>
      </label>
    {/if}
    <label>Variação mensal dos cenários (R$)<input bind:value={stress} inputmode="decimal" /></label>
    <label class="check"><input type="checkbox" bind:checked={fuel} /> Incluir combustível estimado como gasto adicional</label>
    <label class="check"><input type="checkbox" bind:checked={includeEstimates} /> Usar estimativas por categoria na referência</label>
    <button class="primary" disabled={simulating}>{simulating ? 'Simulando…' : 'Simular'}</button>
  </form>
  {#if simulationError}<p role="alert">{simulationError}</p>{/if}
  {#if simulation}
    <p>Saldo livre: {money(simulation.baseline_available_cents)} de referência e {money(simulation.available_cents)} na simulação.</p>
    {#if simulation.first_negative_date && !hidden}
      <p>Primeiro saldo negativo no cenário realista em {dateLabel(simulation.first_negative_date)}.</p>
    {/if}
    {#if simulation.beyond_horizon_cents > 0}
      <p>Comprometido após o horizonte: {money(simulation.beyond_horizon_cents)}.</p>
    {/if}
    {#each simulation.goal_plans.filter(goal => goal.remaining_cents > 0) as goal (goal.id)}
      <p>{goal.name} · {goal.expected_month ? monthLabel(goal.expected_month) : 'Sem conclusão prevista'} no cenário realista.</p>
    {/each}
    <div class="table-wrap">
      <table>
        <thead><tr><th>Mês</th><th>Referência</th><th>Otimista</th><th>Realista</th><th>Pessimista</th><th>Risco simulado</th></tr></thead>
        <tbody>
          {#each simulation.months as period (period.month)}
            <tr><th scope="row">{monthLabel(period.month)}</th><td>{money(period.base_cents)}</td><td>{money(period.optimistic_cents)}</td><td>{money(period.realistic_cents)}</td><td>{money(period.pessimistic_cents)}</td>
              <td>{period.risk_bps === null || hidden ? '—' : (period.risk_bps / 100).toLocaleString('pt-BR') + '%'}</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if simulation.months[0]?.risk_bps !== null}<p>O risco usa variações mensais aleatórias dentro do valor informado.</p>{/if}
  {/if}
</section>

<section class="panel analysis-panel">
  <h2>Projeção da casa</h2>
  <p>Considera os gastos compartilhados e as rendas de referência confirmadas.</p>
  <form class="controls" onsubmit={(event) => { event.preventDefault(); void loadHousehold(); }}>
    <label>Minha renda simulada (R$, opcional)<input bind:value={householdIncome} inputmode="decimal" /></label>
    <button class="primary" disabled={loadingHousehold}>{loadingHousehold ? 'Projetando…' : 'Projetar despesas da casa'}</button>
  </form>
  {#if householdError}<p role="alert">{householdError}</p>{/if}
  {#if household}
    <div class="table-wrap">
      <table>
        <thead><tr><th>Mês</th><th>Renda de referência</th><th>Pendente na casa</th><th>Minha cota</th><th>Cota simulada</th><th>Acerto líquido</th></tr></thead>
        <tbody>
          {#each household as period (period.month)}
            <tr><th scope="row">{monthLabel(period.month)}</th><td>{period.all_confirmed ? money(period.reference_income_cents) : 'Parcial'}</td><td>{money(period.pending_cents)}</td><td>{money(period.own_share_cents)}</td><td>{period.adjusted_share_cents === null ? '—' : money(period.adjusted_share_cents)}</td><td>{money(period.net_settlement_cents)}</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

<style>
  .analysis-panel { margin-block: 20px; }
  .controls { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 190px), 1fr)); align-items: end; gap: 12px; margin-block: 16px; }
  .check { display: flex; align-items: center; }
  .check input { width: auto; }
</style>

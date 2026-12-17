<script lang="ts">
  import type { Account } from './types';
  type Jar = { id: number; name: string; kind: 'jar' | 'investment' | 'manual'; balance_cents: number;
    history: { month: string; amount_cents: number }[] };
  let { api, accounts, money, cents, monthLabel, today, onChanged }: {
    api: <T>(path: string, method?: string, body?: unknown) => Promise<T>;
    accounts: Account[]; money: (value: number) => string; cents: (input: string) => number;
    monthLabel: (month: string) => string; today: string; onChanged: () => Promise<void>;
  } = $props();

  let jars = $state<Jar[] | null>(null);
  let name = $state('');
  let kind = $state<Jar['kind']>('jar');
  let editing = $state<Jar | null>(null);
  let account = $state<number | undefined>();
  let amount = $state('');
  let balanceMonth = $state('');
  let requestKey = '';
  let error = $state('');
  let notice = $state('');
  let busy = $state(false);
  const kinds = { jar: 'Cofrinho', investment: 'Investimento', manual: 'Saldo manual' };

  async function load() {
    try { jars = await api<Jar[]>('/savings'); }
    catch (e) { error = (e as Error).message; }
  }
  $effect(() => { void load(); });

  async function create() {
    if (busy) return;
    busy = true;
    error = notice = '';
    try {
      await api('/savings', 'POST', { name, kind });
      name = '';
      notice = 'Cofrinho criado.';
      await load();
    } catch (e) { error = (e as Error).message; }
    finally { busy = false; }
  }
  function open(jar: Jar) {
    editing = jar;
    account = undefined;
    amount = '';
    balanceMonth = today.slice(0, 7);
    if (jar.kind === 'manual') chooseMonth(balanceMonth);
    requestKey = Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('');
    error = notice = '';
  }
  function chooseMonth(month: string) {
    const existing = editing?.history.find(item => item.month === month);
    amount = existing ? (existing.amount_cents / 100).toFixed(2).replace('.', ',') : '';
  }
  async function save() {
    if (busy || !editing) return;
    let value: number;
    try { value = cents(amount); }
    catch (e) { error = (e as Error).message; return; }
    const manual = editing.kind === 'manual';
    if (!amount.trim() || !Number.isSafeInteger(value) || value < 0 || (!manual && (!value || !account))) {
      error = 'Confira o valor e a conta de origem.';
      return;
    }
    busy = true;
    error = notice = '';
    try {
      if (manual) await api(`/savings/${editing.id}/balance`, 'PUT', { month: balanceMonth, amount_cents: value });
      else await api(`/savings/${editing.id}/deposits`, 'POST', { account_id: account, amount_cents: value, request_key: requestKey });
      notice = manual ? 'Saldo mensal salvo.' : 'Aporte registrado.';
      editing = null;
      await load();
      if (!manual) await onChanged();
    } catch (e) { error = (e as Error).message; }
    finally { busy = false; }
  }
</script>

<section class="panel">
  <div class="panel-heading"><h2>Novo cofrinho</h2></div>
  <form class="savings-form" onsubmit={(event) => { event.preventDefault(); void create(); }}>
    <label>Nome<input bind:value={name} required maxlength="100" placeholder="Ex.: FGTS" /></label>
    <label>Tipo<select bind:value={kind}>
      <option value="jar">Cofrinho</option><option value="investment">Investimento</option><option value="manual">Saldo manual</option>
    </select></label>
    <button class="primary" disabled={busy}>Criar cofrinho</button>
  </form>
  {#if error}<p class="form-error" role="alert">{error}</p>{/if}
  {#if notice}<p class="form-success" role="status">{notice}</p>{/if}
</section>

{#if editing}
  <section class="panel savings-panel">
    <h2>{editing.kind === 'manual' ? 'Registrar saldo' : 'Fazer aporte'} · {editing.name}</h2>
    <form class="savings-form" onsubmit={(event) => { event.preventDefault(); void save(); }}>
      {#if editing.kind === 'manual'}
        <label>Mês<input type="month" bind:value={balanceMonth} max={today.slice(0, 7)} onchange={() => chooseMonth(balanceMonth)} required /></label>
      {:else}
        <label>Conta de origem<select bind:value={account} required>
          <option value={undefined} disabled>Selecione uma conta</option>
          {#each accounts as source (source.id)}<option value={source.id}>{source.name} · {money(source.balance_cents)}</option>{/each}
        </select></label>
      {/if}
      <label>{editing.kind === 'manual' ? 'Saldo (R$)' : 'Valor do aporte (R$)'}<input bind:value={amount} inputmode="decimal" required /></label>
      <div class="savings-actions">
        <button class="primary" disabled={busy}>Salvar</button>
        <button type="button" class="secondary" onclick={() => { editing = null; error = ''; }} disabled={busy}>Cancelar</button>
      </div>
    </form>
  </section>
{/if}

{#if jars === null}
  <p class="savings-panel">Carregando cofrinhos…</p>
{:else if jars.length}
  <div class="account-grid savings-panel">
    {#each jars as jar (jar.id)}
      <article class="panel">
        <div class="panel-heading"><div><h2>{jar.name}</h2><p>{kinds[jar.kind]}</p></div></div>
        <strong class="large-value">{money(jar.balance_cents)}</strong>
        <button class="secondary savings-panel" disabled={busy} onclick={() => open(jar)}>{jar.kind === 'manual' ? 'Registrar saldo mensal' : 'Fazer aporte'}</button>
        {#if jar.history.length}
          <details class="savings-panel">
            <summary>Histórico mensal</summary>
            <dl class="savings-history">
              {#each jar.history as item (item.month)}<div><dt>{monthLabel(item.month)}</dt><dd>{money(item.amount_cents)}</dd></div>{/each}
            </dl>
          </details>
        {/if}
      </article>
    {/each}
  </div>
{/if}

<style>
  .savings-panel { margin-top: 1rem; }
  .savings-form {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) auto;
    align-items: end;
    gap: 16px;
    margin-top: 12px;
  }
  .savings-form > label { min-width: 0; }
  .savings-actions { display: flex; flex-wrap: wrap; gap: 8px; }

  @media (max-width: 900px) {
    .savings-form { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .savings-form > :last-child { grid-column: 1 / -1; justify-self: start; }
  }
  @media (max-width: 480px) {
    .savings-form { grid-template-columns: minmax(0, 1fr); gap: 12px; }
    .savings-form > :last-child { justify-self: stretch; }
  }
  .large-value { display: block; }
  .savings-history div { display: flex; justify-content: space-between; gap: 12px; padding: 8px 0; border-top: 1px solid var(--line); }
  .savings-history dd { margin: 0; }
</style>

<script lang="ts">
  import { onMount } from 'svelte';
  import InvoiceCSV from './InvoiceCSV.svelte';
  import type { Account, Category } from './types';
  type StatementLine = {
    id: number; shared: boolean; date: string; description: string; amount_cents: number;
    category_id: number | null;
    subscription: boolean;
    installment_no: number | null; installment_total: number | null;
  };
  type Statement = {
    month: string; status: string; total_cents: number; due_cents: number; due_date: string | null; closing_date: string | null;
    lines: StatementLine[];
  };
  let {card, month, accounts, csrf, api, money, onChanged, categories}: {
    card:number; month:string; accounts: Account[]; csrf:string;
    api:<T>(path:string,method?:string,body?:unknown)=>Promise<T>;
    money:(amount:number)=>string; onChanged:()=>Promise<void>;
    categories: Category[];
  } = $props();
  let statement = $state<Statement | null>(null), selectedAccount = $state('');
  let error = $state(''), busy = $state(false), feedback = $state('');
  let editingLine = $state<StatementLine | null>(null);
  let currentInstallment = $state<number | undefined>();
  let totalInstallments = $state<number | undefined>();
  let paying = $state(false);

  let search = $state('');
  let categoryFilter = $state('all');
  let categoryOrder = $state('date');
  const categoryNames = $derived(new Map(categories.map(({id, name}) => [id, name])));
  const collator = new Intl.Collator('pt-BR', { sensitivity: 'base' });

  function categoryName(id: number | null) {
    return id === null ? 'Sem categoria' : categoryNames.get(id) ?? 'Sem categoria';
  }

  function normalizeSearch(value: string) {
    return value.normalize('NFD').replace(/\p{M}/gu, '').toLocaleLowerCase('pt-BR');
  }

  const visibleLines = $derived.by(() => {
    const query = normalizeSearch(search.trim());
    const filtered = (statement?.lines ?? []).filter((line) => {
      const category = categoryName(line.category_id);
      return (categoryFilter === 'all' || (categoryFilter === 'none'
        ? line.category_id === null
        : String(line.category_id) === categoryFilter))
        && (normalizeSearch(line.description).includes(query) || normalizeSearch(category).includes(query));
    });
    if (categoryOrder === 'date') return filtered;
    const direction = categoryOrder === 'category-asc' ? 1 : -1;
    return filtered.sort((a, b) =>
      direction * collator.compare(categoryName(a.category_id), categoryName(b.category_id)),
    );
  });

  function editInstallment(line: StatementLine) {
    const current = line.installment_no ?? 1;
    currentInstallment = current;
    totalInstallments = Math.max(2, current, line.installment_total ?? 2);
    editingLine = line;
    error = feedback = '';
  }

  async function saveInstallment(remove = false) {
    if (busy || !editingLine) return;
    const current = currentInstallment;
    const total = totalInstallments;
    if (!remove && (current === undefined || total === undefined || total < current)) {
      error = 'O total de parcelas deve ser igual ou maior que a parcela atual.';
      return;
    }
    busy = true;
    error = feedback = '';
    try {
      await api(`/invoice-lines/${editingLine.id}/installment`, 'PUT', {
        current: remove ? null : current,
        remaining: remove ? null : (total ?? 0) - (current ?? 0),
      });
      editingLine = null;
      await refresh();
      if (!error) feedback = remove ? 'Marcação de parcela removida.' : 'Parcela atualizada.';
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  let sharingLine = $state<number | null>(null);
  async function refresh() {
    try {
      statement = await api<Statement>('/cards/' + card + '/invoice?month=' + month);
    } catch(e) { statement = null; error = (e as Error).message; }
  }
  onMount(() => { void refresh(); });
  async function share(lineId: number) {
    if (busy) return;
    busy = true;
    sharingLine = lineId;
    error = '';
    feedback = '';
    try {
      await api('/invoice-lines/' + lineId + '/share', 'POST');
      await refresh();
      feedback = 'Compra compartilhada. Você pode alterar o rateio em Nossa casa.';
      await onChanged();
    } catch (e) { error = (e as Error).message; }
    finally { sharingLine = null; busy = false; }
  }
  async function toggleSubscription(line: StatementLine) {
    if (busy) return;
    busy = true;
    error = feedback = '';
    try {
      await api(`/invoice-lines/${line.id}/subscription`, 'PUT', { subscription: !line.subscription });
      await refresh();
      if (!error) feedback = line.subscription ? 'Assinatura desmarcada.' : 'Gasto marcado como assinatura.';
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function pay() {
    if (busy || !statement?.due_cents || !selectedAccount) return;
    busy = paying = true;
    error = '';
    try {
      await api('/cards/' + card + '/invoice/pay', 'POST', {
        month, account_id:Number(selectedAccount), amount_cents:statement.due_cents
      });
      feedback = 'Fatura paga. A transferência foi registrada em Transações.';
      await onChanged();
    } catch(e) { error = (e as Error).message; }
    finally { await refresh(); busy = paying = false; }
  }
</script>

<section class="panel">
  {#if error}<p class="form-error" role="alert">{error}</p>{/if}
  {#if feedback}<p class="form-success" role="status">{feedback}</p>{/if}
  {#if statement}
    <div class="panel-heading"><div>
      <h2>Fatura {month.slice(5)}/{month.slice(0,4)}</h2>
      <p>{statement.lines.length} gasto(s) · {statement.status === 'paid' ? 'Paga' : 'Em aberto'}</p>
      {#if statement.closing_date}<p>Fechamento em {statement.closing_date.split('-').reverse().join('/')}</p>{/if}
      {#if statement.due_date}<p>Vencimento em {statement.due_date.split('-').reverse().join('/')}</p>{/if}
    </div><strong>{money(statement.total_cents)}</strong></div>
    {#if statement.lines.length}
      <div class="statement-filters">
        <label>Buscar gastos<input type="search" bind:value={search} placeholder="Estabelecimento ou categoria" /></label>
        <label>Categoria<select bind:value={categoryFilter}>
          <option value="all">Todas as categorias</option>
          <option value="none">Sem categoria</option>
          {#each categories.filter((category) => category.type === 'expense') as category (category.id)}
            <option value={String(category.id)}>{category.name}</option>
          {/each}
        </select></label>
        <label>Ordenar por<select bind:value={categoryOrder}>
          <option value="date">Data da compra</option>
          <option value="category-asc">Categoria · A–Z</option>
          <option value="category-desc">Categoria · Z–A</option>
        </select></label>
      </div>
      <div class="statement-table"><table>
        <thead><tr><th>Data da compra</th><th>Estabelecimento</th><th aria-sort={categoryOrder === 'date' ? undefined : categoryOrder === 'category-asc' ? 'ascending' : 'descending'}>Categoria</th><th>Valor</th><th>Parcela</th><th>Nossa casa</th></tr></thead>
        <tbody>{#each visibleLines as line (line.id)}<tr><td>{line.date.split('-').reverse().join('/')}</td>
          <td>{line.description}
            <small><button class="text-button" aria-pressed={line.subscription} disabled={busy || statement.status === 'cancelled'}
              onclick={() => toggleSubscription(line)}>{line.subscription ? 'Assinatura · remover' : 'Marcar assinatura'}</button></small>
          </td><td>{categoryName(line.category_id)}</td><td>{money(line.amount_cents)}</td>
          <td>
            {#if line.installment_no && line.installment_total && line.installment_total > 1}
              <strong>{line.installment_no} de {line.installment_total}</strong>
              <small>Faltam {line.installment_total - line.installment_no}</small>
            {/if}
            <button class="text-button" disabled={busy || statement.status === 'cancelled'} onclick={() => editInstallment(line)}>
              {line.installment_total && line.installment_total > 1 ? 'Editar parcela' : 'Marcar como parcela'}
            </button>
          </td><td>
            {#if line.shared}Compartilhado{:else}
              <button class="secondary small-button" disabled={busy} onclick={() => void share(line.id)}>
                {sharingLine === line.id ? 'Compartilhando…' : 'Compartilhar'}
              </button>
            {/if}
          </td></tr>
        {:else}
          <tr><td colspan="6">Nenhum gasto corresponde à busca e ao filtro.</td></tr>
        {/each}</tbody>
      </table></div>
      {#if editingLine}
        <form class="installment-form" onsubmit={(event) => { event.preventDefault(); void saveInstallment(); }}>
          <h3>Parcela de {editingLine.description}</h3>
          <label>Parcela atual<input type="number" required min="1" max="60" step="1" bind:value={currentInstallment} disabled={busy} /></label>
          <label>Total de parcelas<input type="number" required min={Math.max(2, currentInstallment ?? 1)} max="60" step="1" bind:value={totalInstallments} disabled={busy} /></label>
          <div class="installment-actions">
            <button class="primary" disabled={busy}>Salvar parcela</button>
            <button type="button" class="secondary" disabled={busy} onclick={() => { editingLine = null; error = ''; }}>Cancelar</button>
            {#if editingLine.installment_total && editingLine.installment_total > 1}
              <button type="button" class="text-button" disabled={busy} onclick={() => void saveInstallment(true)}>Remover marcação</button>
            {/if}
          </div>
        </form>
      {/if}
      {#if statement.due_cents > 0}
        <form onsubmit={(e) => {e.preventDefault(); void pay();}}>
          <label>Conta de saída<select bind:value={selectedAccount} required disabled={busy}>
            <option value="">Escolha a conta</option>
            {#each accounts as a}<option value={String(a.id)}>{a.name}</option>{/each}
          </select></label>
          <button class="primary" disabled={busy || !selectedAccount}>{paying ? 'Pagando…' : 'Pagar fatura'} · {money(statement.due_cents)}</button>
        </form>
      {/if}
    {:else}<p>Nenhum gasto nesta fatura.</p>{/if}
  {:else if !error}<p>Carregando fatura…</p>{/if}
</section>
{#if statement?.status === 'open'}
  <InvoiceCSV {card} {month} {csrf} {money} {categories} onImported={refresh} />
{/if}
<style>
  .statement-filters {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr));
    gap: 12px;
    margin-bottom: 1rem;
  }
  .statement-table { max-height: 28rem; overflow: auto; }
  form { margin-top: 1rem; }
  .installment-form {
    padding: 1rem;
    border: 1px solid var(--line);
    border-radius: 12px;
    background: var(--surface-muted);
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
    gap: 12px;
  }
  .installment-form h3, .installment-actions { grid-column: 1 / -1; }
  .installment-actions { display: flex; flex-wrap: wrap; gap: 8px; }

</style>

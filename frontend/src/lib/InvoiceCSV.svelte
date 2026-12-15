<script lang="ts">
  import type { Category } from './types';
  type Review = {
    token: string; total_cents: number; new_cents: number; new_count: number; duplicate_count: number;
    lines: { date: string; description: string; amount_cents: number; duplicate: boolean; suggested_category_id?: number }[];
  };
  let { card, month, csrf, money, onImported, categories }: {
    card: number; month: string;
    csrf: string; money: (amount: number) => string; onImported: () => Promise<void>;
    categories: Category[];
  } = $props();
  let file = $state<File | null>(null);
  let review = $state<Review | null>(null), busy = $state(false);
  let error = $state(''), status = $state('');
  let input: HTMLInputElement;
  let choices = $state<Record<number, number>>({});

  function resetReview() {
    review = null;
    choices = {};
    error = '';
    status = '';
  }
  async function readInvoice(confirm = false) {
    if (!file || !card || busy || (confirm && !review)) return;
    busy = true;
    error = '';
    status = '';
    try {
      const form = new FormData();
      form.append('file', file);
      form.append('card_id', String(card));
      form.append('month', month);
      if (confirm && review) {
        form.append('token', review.token);
        form.append('categories', JSON.stringify(choices));
      }
      const response = await fetch('/api/v1/imports/csv' + (confirm ? '/confirm' : ''), {
        method: 'POST', headers: { 'X-CSRF-Token': csrf }, body: form,
      });
      const result = await response.json();
      if (!response.ok) {
        if (response.status === 409) review = null;
        throw Error(result.error || 'Falha ao processar a fatura.');
      }
      if (confirm) {
        status = result.inserted + ' gasto(s) importado(s). Já existentes: ' + result.skipped + '.';
        review = null;
        file = null;
        input.value = '';
        await onImported();
      } else {
        review = result;
        choices = {};
        review?.lines.forEach((line, index) => {
          if (!line.duplicate && line.suggested_category_id) choices[index] = line.suggested_category_id;
        });
      }
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel card-registration">
  <div class="panel-heading"><div><h2>Importar fatura</h2><p>Revise os gastos do CSV ou PDF textual antes de confirmar.</p></div></div>
  <form onsubmit={(e) => { e.preventDefault(); void readInvoice(); }}>
    <label>Arquivo CSV ou PDF<input type="file" accept=".csv,text/csv,.pdf,application/pdf" bind:this={input} disabled={busy}
      onchange={(e) => { resetReview(); file = e.currentTarget.files?.[0] ?? null; }} /></label>

    <button class="secondary" disabled={busy || !file || !card}>{busy && !review ? 'Lendo…' : 'Revisar fatura'}</button>
  </form>
  {#if error}<p role="alert" class="form-error">{error}</p>{/if}
  {#if status}<p role="status" class="form-success">{status}</p>{/if}
  {#if review}
    <h3>Gastos da fatura</h3>
    <p>{review.lines.length} gasto(s) · Total da fatura <strong>{money(review.total_cents)}</strong></p>
    <div class="review-table"><table>
      <thead><tr><th>Data</th><th>Estabelecimento</th><th>Valor</th><th>Categoria</th><th>Importação</th></tr></thead>
      <tbody>{#each review.lines as line, index}<tr>
        <td>{line.date.split('-').reverse().join('/')}</td><td>{line.description}</td><td>{money(line.amount_cents)}</td>
        <td>{#if !line.duplicate}
          <select aria-label={'Categoria de ' + line.description} bind:value={choices[index]} disabled={busy}>
            <option value={undefined}>Sem categoria</option>
            {#each categories.filter(item => item.type === 'expense') as item (item.id)}
              <option value={item.id}>{item.name}</option>
            {/each}
          </select>
        {/if}</td>
        <td>{line.duplicate ? 'Já importado' : 'Novo'}</td>
      </tr>{/each}</tbody>
    </table></div>
    <p>{review.new_count} novo(s) · {money(review.new_cents)} a importar · {review.duplicate_count} já existente(s)</p>
    <button class="primary" disabled={busy || !review.new_count} onclick={() => void readInvoice(true)}>
      {busy ? 'Processando…' : 'Confirmar importação'}
    </button>
    <button class="secondary" disabled={busy} onclick={resetReview}>Cancelar</button>
  {/if}
</section>

<style>
  form { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 12px; align-items: end; }
  @media (max-width: 600px) { form { grid-template-columns: minmax(0, 1fr); } }
  .review-table { overflow: auto; max-height: 26rem; }
  h3 { margin-top: 1.5rem; }
  th, td { text-align: left; padding: .6rem .8rem; }
</style>

<script lang="ts">
  type Period = { label: string; income: number; repass?: number; expense: number; projected?: boolean; balance?: number };
  let { periods, money }: { periods: Period[]; money: (value: number) => string } = $props();
  let selected = $state('');
  const maximum = $derived(Math.max(1, ...periods.flatMap(period => [period.income + (period.repass ?? 0), period.expense])));
  const active = $derived(periods.find(period => period.label === selected) ?? periods.at(-1));
</script>

<div class="monthly-chart">
  {#if active}
    <div class="chart-readout" aria-live="polite">
      <strong>{active.label} · {active.projected ? 'Projeção' : 'Realizado'}</strong>
      <span>Receitas {money(active.income)}</span>
      {#if active.repass}<span class="repass-value">Repasse previsto {money(active.repass)}</span>{/if}
      <span>Despesas {money(active.expense)}</span>
      {#if active.balance !== undefined}<span>Saldo {money(active.balance)}</span>{/if}
    </div>
  {/if}
  <div class="columns">
    {#each periods as period (period.label)}
      <button type="button" class:projected={period.projected} class:active={period === active}
        aria-label={`${period.label}, ${period.projected ? 'projeção' : 'realizado'}: receitas ${money(period.income)}${period.repass ? ', repasse previsto ' + money(period.repass) : ''}, despesas ${money(period.expense)}${period.balance === undefined ? '' : ', saldo ' + money(period.balance)}`}
        onpointerenter={() => selected = period.label} onfocus={() => selected = period.label} onclick={() => selected = period.label}>
        <span class="columns-bars" aria-hidden="true">
          <span class="income-stack">
            {#if period.income > 0}<span class="chart-bar income" style:height={`${period.income / maximum * 100}%`}></span>{/if}
            {#if period.repass}<span class="chart-bar repass" style:height={`${period.repass / maximum * 100}%`}></span>{/if}
          </span>
          <span class="chart-bar expense" class:empty={period.expense === 0} style:height={`${period.expense / maximum * 100}%`}></span>
        </span>
        <span class="month">{period.label}</span>
      </button>
    {/each}
  </div>
  <div class="legend"><span><i class="income"></i> Receitas</span><span><i class="expense"></i> Despesas</span>{#if periods.some(period => period.repass)}<span><i class="repass"></i> Repasse previsto</span>{/if}<span><i class="dashed"></i> Projetado</span></div>
</div>

<style>
  .monthly-chart { min-width: 0; }
  .chart-readout, .legend { display: flex; flex-wrap: wrap; gap: .35rem 1rem; padding: .65rem; }
  .chart-readout { background: var(--surface-muted); border-radius: 8px; min-height: 44px; }
  .columns { display: flex; overflow-x: auto; padding: 5px; margin-top: .75rem; }
  .columns button { display: grid; grid-template-rows: 140px auto; gap: 4px; flex: 1 0 39px; border-radius: 6px; padding: 4px; min-width: 0; }
  .columns button.active { background: var(--accent-soft); }
  .columns-bars { display: flex; align-items: end; justify-content: center; gap: 4px; border-bottom: 1px solid var(--line); background: repeating-linear-gradient(to top, transparent 0 calc(25% - 1px), var(--line) calc(25% - 1px) 25%); }
  .columns-bars > span { width: min(32%, 16px); }
  .chart-bar { display: block; border-radius: 3px 3px 0 0; }
  .income-stack { display: flex; flex-direction: column-reverse; height: 100%; }
  .repass { background: #e88724; color: #a84c09; }
  .repass-value { color: #a84c09; font-weight: 650; }
  .income { background: var(--positive); color: var(--positive); }
  .expense { background: var(--danger); color: var(--danger); }
  .projected .chart-bar:not(.empty):not(.repass) { border: 1px dashed currentColor; background: color-mix(in srgb, currentColor 26%, transparent); }
  .columns-bars .empty { visibility: hidden; }
  .month { font-size: .72rem; }
  .legend { color: var(--muted); align-items: center; }
  .legend i { display: inline-block; width: .8em; height: .8em; border-radius: 2px; }
  .legend .dashed { border: 1px dashed currentColor; }
</style>

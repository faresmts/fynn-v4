<script lang="ts">
  let { values, colors, formattedTotal }: {
    values: number[];
    colors: string[];
    formattedTotal: string;
  } = $props();

  const fill = $derived.by(() => {
    const total = values.reduce((sum, value) => sum + value, 0);
    if (total <= 0) return 'var(--line)';
    let end = 0;
    const stops = values.flatMap((value, index) => {
      if (value <= 0) return [];
      const start = end;
      end += value * 100 / total;
      return [`${colors[index % colors.length]} ${start}% ${end}%`];
    });
    return `conic-gradient(${stops.join(', ')})`;
  });
</script>

<div class="category-donut" style:background={fill}>
  <div><span>Total</span><strong>{formattedTotal}</strong></div>
</div>

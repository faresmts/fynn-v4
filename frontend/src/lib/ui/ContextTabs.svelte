<script lang="ts">
  // Adapted from Luxe Animated Tabs' sliding active treatment (MIT).
  import Icon from '../Icon.svelte';

  let { value, onChange }: {
    value: string;
    onChange: (context: 'personal' | 'household') => void;
  } = $props();
</script>

<div class="segmented context-tabs" class:household={value === 'household'} role="group" aria-label="Contexto financeiro">
  <button type="button" aria-pressed={value === 'personal'} onclick={() => onChange('personal')}>
    <Icon name="wallet" size={17} /> Minhas finanças
  </button>
  <button type="button" aria-pressed={value === 'household'} onclick={() => onChange('household')}>
    <Icon name="home" size={17} /> Nossa casa
  </button>
</div>

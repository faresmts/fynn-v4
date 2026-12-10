<script lang="ts">
  // Adapted from Svelte Animation Components' Magic UI Bento Grid (MIT).
  import type { Snippet } from 'svelte';

  let { children, class: className }: { children: Snippet; class: string } = $props();
</script>

<div class={className}>
  {@render children()}
</div>

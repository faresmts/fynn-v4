<script lang="ts">
  // Adapted from Svelte Animation Components' Magic UI Blur Fade (MIT).
  import type { Snippet } from 'svelte';
  import { motion, useReducedMotion } from 'motion-sv';

  let { children }: { children: Snippet } = $props();
  const reduced = useReducedMotion();
</script>

<motion.div
  initial={reduced.current ? false : { opacity: 0, filter: 'blur(3px)', y: 5 }}
  animate={reduced.current ? { opacity: 1, y: 0 } : { opacity: 1, filter: 'blur(0px)', y: 0 }}
  transition={{ duration: 0.22, ease: 'easeOut' }}
>
  {@render children()}
</motion.div>

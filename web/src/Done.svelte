<script lang="ts">
  import { cubicOut } from 'svelte/easing'
  import { draw, fade, scale } from 'svelte/transition'
  import { t } from './i18n'

  let { title, hint, onclose }: { title: string; hint: string; onclose?: () => void } = $props()
</script>

<div class="done" role="status" in:fade={{ duration: 200 }}>
  <svg viewBox="0 0 64 64" width="72" aria-hidden="true">
    <g in:scale|global={{ start: 0.6, duration: 450, easing: cubicOut }}><circle cx="32" cy="32" r="32" /></g>
    <path d="M20 33l8.5 8.5L45 25" in:draw|global={{ delay: 250, duration: 350 }} />
  </svg>
  <h2>{title}</h2>
  <p class="soft">{hint}</p>
  {#if onclose}<button class="primary" onclick={onclose}>{t.done}</button>{/if}
</div>

<style>
  .done {
    display: grid;
    justify-items: center;
    gap: 0.75rem;
    padding: 1.5rem 0 0;
    text-align: center;
  }

  g {
    transform-origin: center;
  }

  circle {
    fill: var(--ok);
  }

  path {
    fill: none;
    stroke: var(--card);
    stroke-width: 5;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .primary {
    margin-top: 1rem;
  }
</style>

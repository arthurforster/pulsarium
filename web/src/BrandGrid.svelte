<script lang="ts">
  import { HeartPulse } from '@lucide/svelte'
  import { cubicOut } from 'svelte/easing'
  import { fly } from 'svelte/transition'
  import { type Brand, brands } from './brands'
  import { t } from './i18n'

  let { onchoose }: { onchoose: (brand: Brand) => void } = $props()
</script>

<div class="grid">
  {#each brands as brand, i (brand.id)}
    <button onclick={() => onchoose(brand)} in:fly|global={{ y: 12, delay: 40 * i, duration: 400, easing: cubicOut }}>
      {#if brand.logo}
        <svg viewBox={brand.wide ? '0 6 24 12' : '0 0 24 24'} width={brand.wide ? 68 : 34} height="34" aria-hidden="true">
          <path d={brand.logo} />
        </svg>
      {:else}
        <span><HeartPulse size={34} strokeWidth={1.5} aria-hidden="true" /></span>
      {/if}
      {brand.name || t.other}
    </button>
  {/each}
</div>

<style>
  .grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 0.75rem;
  }

  button {
    display: grid;
    place-items: center;
    align-content: center;
    gap: 0.6rem;
    aspect-ratio: 1;
    padding: 0;
    border-radius: 1.25rem;
    background: var(--card);
    font-size: 0.95rem;
    font-weight: 550;
    transition: transform 0.35s var(--ease);
  }

  button:hover {
    transform: translateY(-3px);
  }

  button:active {
    transform: scale(0.97);
  }

  path {
    fill: currentColor;
  }

  span {
    display: grid;
  }
</style>

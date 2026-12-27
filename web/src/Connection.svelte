<!-- One way in which data arrives. -->
<script lang="ts">
  import { ChevronDown } from '@lucide/svelte'
  import type { Component, Snippet } from 'svelte'
  import { cubicOut } from 'svelte/easing'
  import { fly, slide } from 'svelte/transition'

  interface Props {
    icon: Component<{ size?: number; strokeWidth?: number }>
    title: string
    text: string
    problem?: boolean
    /** shown after a click on the title */
    details?: string[]
    children?: Snippet
  }
  let { icon: Icon, title, text, problem = false, details = [], children }: Props = $props()
  let open = $state(false)
</script>

<li class="card" in:fly|global={{ y: 12, duration: 400, easing: cubicOut }} out:fly={{ y: 12, duration: 250 }}>
  <span class="icon"><Icon size={22} strokeWidth={1.75} /></span>
  <div>
    {#if details.length}
      <h3>
        <button aria-expanded={open} onclick={() => (open = !open)}>{title}<ChevronDown size={17} aria-hidden="true" /></button>
      </h3>
    {:else}<h3>{title}</h3>{/if}
    <p class={problem ? 'error' : 'soft'}>{text}</p>
    {#if open}
      <ul transition:slide={{ duration: 250, easing: cubicOut }}>
        {#each details as detail (detail)}<li>{detail}</li>{/each}
      </ul>
    {/if}
  </div>
  {@render children?.()}
</li>

<style>
  .card {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.9rem 0.75rem 0.9rem 1rem;
    border-radius: 1.25rem;
    background: var(--card);
  }

  div {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  p {
    font-size: 0.9rem;
  }

  h3 button {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0;
    font-weight: inherit;
    text-align: left;
  }

  h3 :global(svg) {
    flex: none;
    color: var(--soft);
    transition: transform 0.25s var(--ease);
  }

  [aria-expanded='true'] :global(svg) {
    transform: rotate(180deg);
  }

  ul {
    display: grid;
    gap: 0.3rem;
    padding: 0.5rem 0 0;
    font-size: 0.95rem;
    list-style: none;
  }

  .icon {
    display: grid;
    flex: none;
    margin-right: 0.75rem;
    color: var(--pulse);
  }
</style>

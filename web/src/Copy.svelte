<!-- A value with a button that copies it. -->
<script lang="ts">
  import { Check, Copy } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { scale } from 'svelte/transition'
  import { t } from './i18n'

  let { label, value, secret = false }: { label: string; value: string; secret?: boolean } = $props()
  let shown = $state(false)
  let copied = $state(false)
  let text: HTMLElement

  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      copied = true
      setTimeout(() => (copied = false), 1600)
    } catch {
      shown = true
      await tick()
      getSelection()?.selectAllChildren(text) // Without TLS there is no clipboard.
    }
  }
</script>

<div class="copy">
  <div>
    <span class="soft">{label}</span>
    <code bind:this={text}>{secret && !shown ? '••••••••••••' : value}</code>
  </div>
  <button class="round" onclick={copy} aria-label="{copied ? t.copied : t.copy}: {label}">
    {#if copied}<span in:scale={{ start: 0.5, duration: 200 }}><Check size={18} /></span>{:else}<Copy size={18} />{/if}
  </button>
</div>

<style>
  .copy {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .copy > div {
    flex: 1;
    min-width: 0;
  }

  .soft {
    display: block;
    font-size: 0.85rem;
  }

  code {
    display: block;
    overflow: hidden;
    font-size: 0.9rem;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .round > span {
    display: grid;
    color: var(--ok);
  }
</style>

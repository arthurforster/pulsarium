<!-- A dialog that comes from the bottom of small screens. -->
<script lang="ts">
  import { X } from '@lucide/svelte'
  import { onMount, type Snippet } from 'svelte'
  import { cubicOut } from 'svelte/easing'
  import { fly } from 'svelte/transition'
  import { t } from './i18n'

  let { title, onclose, children }: { title: string; onclose: () => void; children: Snippet } = $props()
  let dialog: HTMLDialogElement

  onMount(() => {
    dialog.showModal()
    document.documentElement.style.overflow = 'hidden'
    return () => (document.documentElement.style.overflow = '')
  })

  function cancel(event: Event) {
    event.preventDefault() // so that the dialog can fly out
    onclose()
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions (Escape works, too) -->
<dialog
  bind:this={dialog}
  aria-labelledby="sheet-title"
  oncancel={cancel}
  onclick={(e) => e.target === dialog && onclose()}
  transition:fly={{ y: 48, duration: 320, easing: cubicOut }}
>
  <div class="content">
    <header>
      <h2 id="sheet-title">{title}</h2>
      <button class="round" onclick={onclose} aria-label={t.close}><X size={20} /></button>
    </header>
    {@render children()}
  </div>
</dialog>

<style>
  dialog {
    width: min(100%, 30rem);
    max-width: none;
    max-height: 92dvh;
    margin: auto;
    padding: 0;
    border: 0;
    border-radius: 1.75rem;
    background: var(--card);
    color: var(--ink);
    overflow-y: auto;
    overscroll-behavior: contain;
  }

  dialog::backdrop {
    background: rgb(8 10 13 / 0.45);
    animation: appear 0.3s;
  }

  .content {
    padding: 1.5rem;
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 1.25rem;
  }

  header .round {
    margin: -0.5rem;
  }

  @keyframes appear {
    from {
      opacity: 0;
    }
  }

  @media (max-width: 34rem) {
    dialog {
      width: 100%;
      margin-bottom: 0;
      border-radius: 1.75rem 1.75rem 0 0;
    }
  }
</style>

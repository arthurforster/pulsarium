<!-- Switches between the members of a family. Only the owner sees it. -->
<script lang="ts">
  import { Pencil, UserPlus } from '@lucide/svelte'
  import type { State } from './api'
  import { t } from './i18n'
  import PersonSheet from './PersonSheet.svelte'

  interface Props {
    status: State
    refresh: () => Promise<void>
    choose: (id: string) => Promise<void>
  }
  let { status, refresh, choose }: Props = $props()

  let sheet = $state<'add' | 'edit'>()
  const current = $derived(status.people.find(({ id }) => id === status.person))
</script>

<nav aria-label={t.people}>
  {#each status.people as person (person.id)}
    <button class="person" aria-pressed={person.id === status.person} onclick={() => choose(person.id)}>{person.name}</button>
  {/each}
  <button class="round" onclick={() => (sheet = 'edit')} aria-label={t.editPerson} title={t.editPerson}><Pencil size={17} /></button>
  <button class="round add" onclick={() => (sheet = 'add')} aria-label={t.addPerson} title={t.addPerson}><UserPlus size={18} /></button>
</nav>

{#if sheet}
  <PersonSheet
    person={sheet === 'edit' ? current : undefined}
    {refresh}
    {choose}
    onclose={() => (sheet = undefined)}
  />
{/if}

<style>
  nav {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }

  .person {
    max-width: 12rem;
    min-height: 2.5rem;
    padding: 0 1rem;
    overflow: hidden;
    border-radius: 1.25rem;
    background: var(--card);
    font-weight: 550;
    text-overflow: ellipsis;
    white-space: nowrap;
    transition: background 0.25s, color 0.25s;
  }

  .person[aria-pressed='true'] {
    background: var(--button);
    color: var(--on-button);
  }

  .add {
    margin-left: auto;
  }
</style>

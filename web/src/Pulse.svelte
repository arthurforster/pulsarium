<!-- A heartbeat that is flat until data arrives. -->
<script lang="ts">
  let { alive }: { alive: boolean } = $props()

  const beat = 'M0 40H150l12-9 12 9h14l7 8 13-42 14 60 9-26h17l14-13 15 13H440'
</script>

<svg viewBox="0 0 440 72" aria-hidden="true">
  <path class="base" d={alive ? beat : 'M0 40H440'} />
  {#if alive}<path class="beat" pathLength="100" d={beat} />{/if}
</svg>

<style>
  svg {
    display: block;
    width: 100%;
    overflow: visible;
  }

  path {
    fill: none;
    stroke-width: 2.5;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .base {
    stroke: var(--line);
  }

  .beat {
    stroke: var(--pulse);
    stroke-dasharray: 34 100;
    stroke-dashoffset: 34;
    animation: run 3.2s cubic-bezier(0.45, 0.1, 0.4, 0.95) infinite;
  }

  @keyframes run {
    to {
      stroke-dashoffset: -100;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .beat {
      stroke-dasharray: none;
      stroke-dashoffset: 0;
      animation: none;
    }
  }
</style>

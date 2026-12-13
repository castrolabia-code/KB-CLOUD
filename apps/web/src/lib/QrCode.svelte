<script lang="ts">
  // Renders a QR code as inline SVG markup (no {@html}, no data: URIs: CSP-safe).
  // Always dark-on-light with a quiet zone, as scanners expect, whatever the theme.
  import { encode } from "uqr";

  let { value, label, size = 220 }: { value: string; label: string; size?: number } = $props();

  let qr = $derived(encode(value, { ecc: "M", border: 4 }));
  let path = $derived.by(() => {
    let d = "";
    qr.data.forEach((row, y) => row.forEach((on, x) => { if (on) d += `M${x} ${y}h1v1h-1z`; }));
    return d;
  });
</script>

<svg role="img" aria-label={label} width={size} height={size} viewBox={`0 0 ${qr.size} ${qr.size}`} shape-rendering="crispEdges">
  <rect width={qr.size} height={qr.size} fill="#fff" />
  <path d={path} fill="#000" />
</svg>

<style>
  svg { display: block; border-radius: var(--kb-radius-sm); }
</style>

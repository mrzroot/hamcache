import { useEffect, useRef } from 'react';

export type SimScenario = 'hit' | 'miss' | 'offline';

interface CrateParticle {
  x0: number;
  y0: number;
  t: number;
  sp: number;
  bend: number;
  size: number;
  tag: string;
  color: string;
}

interface Props {
  mode: SimScenario;
  pulse: number;
  hostRef: React.RefObject<HTMLElement | null>;
  targetRef: React.RefObject<HTMLElement | null>;
}

const MODE_COLORS: Record<SimScenario, string[]> = {
  hit: ['#10b981', '#34d399', '#38bdf8'],
  miss: ['#38bdf8', '#0ea5e9', '#10b981'],
  offline: ['#f59e0b', '#fbbf24', '#10b981'],
};
const TAGS = ['npm', 'pypi', 'go', 'oci'];

export function BunkerCanvas({ mode, pulse, hostRef, targetRef }: Props) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const modeRef = useRef<SimScenario>(mode);
  const glowRef = useRef(0);
  const particlesRef = useRef<CrateParticle[]>([]);

  useEffect(() => {
    modeRef.current = mode;
    glowRef.current = 1;
  }, [mode, pulse]);

  useEffect(() => {
    const canvas = canvasRef.current;
    const host = hostRef.current;
    if (!canvas || !host) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    const rm = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    let w = 0;
    let h = 0;
    let dpr = 1;
    let raf = 0;
    let last = performance.now();
    let visible = true;

    const palette = () => MODE_COLORS[modeRef.current];

    const spawnEdge = (): CrateParticle => {
      const side = Math.random();
      const x0 = side < 0.5 ? Math.random() * w : side < 0.75 ? -16 : w + 16;
      const y0 = side < 0.5 ? -16 : Math.random() * h;
      const cols = palette();
      return {
        x0,
        y0,
        t: Math.random(),
        sp: 0.16 + Math.random() * 0.14,
        bend: (Math.random() - 0.5) * 230,
        size: 3.4 + Math.random() * 2.2,
        tag: TAGS[Math.floor(Math.random() * TAGS.length)],
        color: cols[Math.floor(Math.random() * cols.length)],
      };
    };

    const spawnBurst = (x: number, y: number) => {
      const cols = palette();
      for (let i = 0; i < 18; i += 1) {
        particlesRef.current.push({
          x0: x + (Math.random() - 0.5) * 26,
          y0: y + (Math.random() - 0.5) * 26,
          t: Math.random() * 0.15,
          sp: 0.72 + Math.random() * 0.35,
          bend: (Math.random() - 0.5) * 240,
          size: 3.8 + Math.random() * 2.2,
          tag: TAGS[i % TAGS.length],
          color: cols[i % cols.length],
        });
      }
      glowRef.current = 1;
    };

    const resize = () => {
      const rect = host.getBoundingClientRect();
      w = Math.max(1, rect.width);
      h = Math.max(1, rect.height);
      dpr = Math.min(2, window.devicePixelRatio || 1);
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
    };

    const targetCenter = () => {
      const hr = host.getBoundingClientRect();
      const tr = targetRef.current?.getBoundingClientRect();
      if (!tr || tr.width === 0) return { tx: w * 0.32, ty: h * 0.5 };
      return {
        tx: tr.left - hr.left + tr.width * 0.5,
        ty: tr.top - hr.top + tr.height * 0.5,
      };
    };

    const drawHex = (cx: number, cy: number, r: number) => {
      ctx.beginPath();
      for (let i = 0; i < 6; i += 1) {
        const a = (Math.PI / 3) * i - Math.PI / 6;
        const px = cx + r * Math.cos(a);
        const py = cy + r * Math.sin(a);
        if (i === 0) ctx.moveTo(px, py);
        else ctx.lineTo(px, py);
      }
      ctx.closePath();
    };

    const draw = (dt: number) => {
      const dark = document.documentElement.getAttribute('data-theme') !== 'light';
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, w, h);

      const { tx, ty } = targetCenter();
      glowRef.current *= Math.pow(0.18, dt);

      // Subtle logistics hex grid rings around bunker center
      const cols = palette();
      const primary = cols[0];
      ctx.save();
      [180, 290, 410].forEach((r, idx) => {
        ctx.strokeStyle = dark
          ? `rgba(${modeRef.current === 'offline' ? '245,158,11' : modeRef.current === 'miss' ? '56,189,248' : '16,185,129'}, ${0.09 + idx * 0.02 + glowRef.current * 0.08})`
          : `rgba(${modeRef.current === 'offline' ? '180,83,9' : '5,150,105'}, ${0.09 + glowRef.current * 0.06})`;
        ctx.lineWidth = idx === 0 ? 1.5 : 1;
        if (modeRef.current === 'offline' && idx === 2) ctx.setLineDash([7, 7]);
        else ctx.setLineDash([]);
        drawHex(tx, ty, r + glowRef.current * 14);
        ctx.stroke();
      });
      ctx.restore();

      const aura = ctx.createRadialGradient(tx, ty, 12, tx, ty, Math.max(240, w * 0.36));
      aura.addColorStop(
        0,
        dark
          ? `rgba(${modeRef.current === 'offline' ? '245,158,11' : '16,185,129'}, ${0.18 + glowRef.current * 0.14})`
          : `rgba(${modeRef.current === 'offline' ? '180,83,9' : '5,150,105'}, 0.12)`,
      );
      aura.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.fillStyle = aura;
      ctx.fillRect(0, 0, w, h);

      // Converging SHA-256 package crates
      const want = w < 720 ? 22 : 44;
      while (particlesRef.current.length < want) {
        particlesRef.current.push(spawnEdge());
      }

      for (let i = particlesRef.current.length - 1; i >= 0; i -= 1) {
        const p = particlesRef.current[i];
        if (!rm) p.t += p.sp * dt;
        if (p.t >= 1) {
          glowRef.current = Math.min(1, glowRef.current + 0.06);
          if (particlesRef.current.length > want) {
            particlesRef.current.splice(i, 1);
          } else {
            particlesRef.current[i] = { ...spawnEdge(), t: 0 };
          }
          continue;
        }
        const u = p.t;
        const k = u * u * (3 - 2 * u);
        const mx = (p.x0 + tx) * 0.5 + p.bend;
        const my = (p.y0 + ty) * 0.5 - p.bend * 0.4;
        const pt = (q: number) => {
          const a = 1 - q;
          return {
            x: a * a * p.x0 + 2 * a * q * mx + q * q * tx,
            y: a * a * p.y0 + 2 * a * q * my + q * q * ty,
          };
        };
        const cur = pt(k);
        const prev = pt(Math.max(0, k - 0.08));
        ctx.strokeStyle = p.color;
        ctx.globalAlpha = (dark ? 0.45 : 0.35) * (1 - u * 0.35);
        ctx.lineWidth = 1.6;
        ctx.beginPath();
        ctx.moveTo(prev.x, prev.y);
        ctx.lineTo(cur.x, cur.y);
        ctx.stroke();

        // Small isometric crate square
        ctx.globalAlpha = dark ? 0.92 : 0.8;
        ctx.fillStyle = p.color;
        const s = p.size;
        ctx.fillRect(cur.x - s, cur.y - s, s * 2, s * 2);
        if (s > 4.8 && w > 820) {
          ctx.font = '600 9px ui-monospace, SFMono-Regular, monospace';
          ctx.textAlign = 'left';
          ctx.fillStyle = dark ? '#e6eef9' : '#0b1a16';
          ctx.globalAlpha = 0.72;
          ctx.fillText(p.tag, cur.x + s + 4, cur.y + 3);
        }
        ctx.globalAlpha = 1;
      }

      // Corner HUD hash watermark
      ctx.fillStyle = primary;
      ctx.globalAlpha = dark ? 0.28 : 0.25;
      ctx.font = '600 11px ui-monospace, SFMono-Regular, monospace';
      ctx.textAlign = 'left';
      ctx.fillText(`SHA-256 BUNKER · MODE=${modeRef.current.toUpperCase()}`, 18, h - 14);
      ctx.globalAlpha = 1;
    };

    const tick = (now: number) => {
      const dt = Math.min(0.05, (now - last) / 1000 || 0.016);
      last = now;
      if (!document.hidden && visible) draw(dt);
      if (!rm) raf = requestAnimationFrame(tick);
    };

    const onPointerDown = (e: PointerEvent) => {
      if ((e.target as HTMLElement)?.closest('a, button, input, select')) return;
      const hr = host.getBoundingClientRect();
      spawnBurst(e.clientX - hr.left, e.clientY - hr.top);
    };

    resize();
    draw(0);
    if (!rm) raf = requestAnimationFrame(tick);
    window.addEventListener('resize', resize);
    host.addEventListener('pointerdown', onPointerDown);

    const io =
      'IntersectionObserver' in window
        ? new IntersectionObserver((entries) => {
            visible = entries[0]?.isIntersecting ?? true;
          })
        : null;
    io?.observe(host);

    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener('resize', resize);
      host.removeEventListener('pointerdown', onPointerDown);
      io?.disconnect();
    };
  }, [hostRef, targetRef]);

  return <canvas ref={canvasRef} className="hc-hero-canvas" aria-hidden="true" />;
}

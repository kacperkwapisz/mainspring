// Mainspring panel. Plain Alpine, no build step.
(() => {
  const ROUTES = ["pool", "sessions", "keys", "meter", "sources", "log", "settings"];
  const DAY = 86400000;

  // ---------- formatting ----------
  const pad = (n) => String(n).padStart(2, "0");
  const fmt = {
    clock(ms) {
      if (!ms) return "";
      const d = new Date(ms), now = new Date();
      const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
      if (d.toDateString() === now.toDateString()) return hm;
      return `${d.toLocaleDateString("en-GB", { weekday: "short" })} ${hm}`;
    },
    day(ms) {
      if (!ms) return "";
      return new Date(ms).toLocaleDateString("en-GB", { weekday: "short", day: "numeric", month: "short" });
    },
    in(ms, now = Date.now()) {
      if (!ms) return "";
      const s = Math.max(0, Math.round((ms - now) / 1000));
      if (s < 60) return "in under a min";
      const m = Math.round(s / 60);
      if (m < 60) return `in ${m} min`;
      const h = Math.floor(m / 60), rm = m % 60;
      if (h < 6) return rm ? `in ${h} h ${rm} min` : `in ${h} h`;
      if (h < 24) return `in ${Math.round(m / 60)} h`;
      const d = Math.floor(h / 24), rh = Math.round(h % 24);
      if (d < 3 && rh) return `in ${d} d ${rh} h`;
      return `in ${Math.round(h / 24)} d`;
    },
    ago(ms, now = Date.now()) {
      if (!ms) return "never";
      const s = Math.max(0, Math.round((now - ms) / 1000));
      if (s < 60) return `${s} s ago`;
      const m = Math.round(s / 60);
      if (m < 60) return `${m} min ago`;
      const h = Math.round(m / 60);
      if (h < 24) return `${h} h ago`;
      return `${Math.round(h / 24)} d ago`;
    },
    tokens(n) {
      n = Number(n) || 0;
      if (n >= 1e9) return (n / 1e9).toFixed(1) + "B";
      if (n >= 1e6) return (n / 1e6).toFixed(1) + "M";
      if (n >= 1e3) return (n / 1e3).toFixed(n >= 1e4 ? 0 : 1) + "k";
      return String(n);
    },
    usd: (n) => "$" + (Number(n) || 0).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 }),
    int: (n) => (Number(n) || 0).toLocaleString("en-US"),
    pct: (v) => (v == null ? "—" : Math.round(v) + "%"),
    plural: (n, one, many) => `${fmt.int(n)} ${n === 1 ? one : many}`,
  };

  // ---------- icons ----------
  // Interface icons: Lucide (ISC), 24px grid. Provider marks: LobeHub icons (MIT), fill-based.
  const ICON = {
    "log": "<path d=\"M13 12h8\"/> <path d=\"M13 18h8\"/> <path d=\"M13 6h8\"/> <path d=\"M3 12h1\"/> <path d=\"M3 18h1\"/> <path d=\"M3 6h1\"/> <path d=\"M8 12h1\"/> <path d=\"M8 18h1\"/> <path d=\"M8 6h1\"/>",
    "image": "<rect width=\"18\" height=\"18\" x=\"3\" y=\"3\" rx=\"2\" ry=\"2\"/> <circle cx=\"9\" cy=\"9\" r=\"2\"/> <path d=\"m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21\"/>",
    "download": "<path d=\"M12 15V3\"/> <path d=\"M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4\"/> <path d=\"m7 10 5 5 5-5\"/>",
    "pool": "<path d=\"M12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83z\"/> <path d=\"M2 12a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 12\"/> <path d=\"M2 17a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 17\"/>",
    "sessions": "<path d=\"M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2\"/>",
    "keys": "<path d=\"M2.586 17.414A2 2 0 0 0 2 18.828V21a1 1 0 0 0 1 1h3a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h1a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h.172a2 2 0 0 0 1.414-.586l.814-.814a6.5 6.5 0 1 0-4-4z\"/> <circle cx=\"16.5\" cy=\"7.5\" r=\".5\" fill=\"currentColor\"/>",
    "meter": "<path d=\"M3 3v16a2 2 0 0 0 2 2h16\"/> <path d=\"M18 17V9\"/> <path d=\"M13 17V5\"/> <path d=\"M8 17v-3\"/>",
    "sources": "<path d=\"M12 22v-5\"/> <path d=\"M15 8V2\"/> <path d=\"M17 8a1 1 0 0 1 1 1v4a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V9a1 1 0 0 1 1-1z\"/> <path d=\"M9 8V2\"/>",
    "settings": "<path d=\"M10 5H3\"/> <path d=\"M12 19H3\"/> <path d=\"M14 3v4\"/> <path d=\"M16 17v4\"/> <path d=\"M21 12h-9\"/> <path d=\"M21 19h-5\"/> <path d=\"M21 5h-7\"/> <path d=\"M8 10v4\"/> <path d=\"M8 12H3\"/>",
    "lock": "<rect width=\"18\" height=\"11\" x=\"3\" y=\"11\" rx=\"2\" ry=\"2\"/> <path d=\"M7 11V7a5 5 0 0 1 10 0v4\"/>",
    "copy": "<rect width=\"14\" height=\"14\" x=\"8\" y=\"8\" rx=\"2\" ry=\"2\"/> <path d=\"M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2\"/>",
    "eye": "<path d=\"M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0\"/> <circle cx=\"12\" cy=\"12\" r=\"3\"/>",
    "eye-off": "<path d=\"M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.8 10.8 0 0 1-1.444 2.49\"/> <path d=\"M14.084 14.158a3 3 0 0 1-4.242-4.242\"/> <path d=\"M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143\"/> <path d=\"m2 2 20 20\"/>",
    "plus": "<path d=\"M5 12h14\"/> <path d=\"M12 5v14\"/>",
    "close": "<path d=\"M18 6 6 18\"/> <path d=\"m6 6 12 12\"/>",
    "back": "<path d=\"m15 18-6-6 6-6\"/>",
    "chevron": "<path d=\"m9 18 6-6-6-6\"/>",
    "more": "<circle cx=\"12\" cy=\"12\" r=\"1\"/> <circle cx=\"19\" cy=\"12\" r=\"1\"/> <circle cx=\"5\" cy=\"12\" r=\"1\"/>",
    "key": "<circle cx=\"10\" cy=\"7\" r=\"1\"/> <circle cx=\"4\" cy=\"20\" r=\"1\"/> <path d=\"M4.7 19.3 19 5\"/> <path d=\"m21 3-3 1 2 2Z\"/> <path d=\"M9.26 7.68 5 12l2 5\"/> <path d=\"m10 14 5 2 3.5-3.5\"/> <path d=\"m18 12 1-1 1 1-1 1Z\"/>",
    "passkey": "<path d=\"M12 10a2 2 0 0 0-2 2c0 1.02-.1 2.51-.26 4\"/> <path d=\"M14 13.12c0 2.38 0 6.38-1 8.88\"/> <path d=\"M17.29 21.02c.12-.6.43-2.3.5-3.02\"/> <path d=\"M2 12a10 10 0 0 1 18-6\"/> <path d=\"M2 16h.01\"/> <path d=\"M21.8 16c.2-2 .131-5.354 0-6\"/> <path d=\"M5 19.5C5.5 18 6 15 6 12a6 6 0 0 1 .34-2\"/> <path d=\"M8.65 22c.21-.66.45-1.32.57-2\"/> <path d=\"M9 6.8a6 6 0 0 1 9 5.2v2\"/>",
    "check": "<path d=\"M20 6 9 17l-5-5\"/>",
    "info": "<circle cx=\"12\" cy=\"12\" r=\"10\"/> <path d=\"M12 16v-4\"/> <path d=\"M12 8h.01\"/>",
    "alert": "<circle cx=\"12\" cy=\"12\" r=\"10\"/> <line x1=\"12\" x2=\"12\" y1=\"8\" y2=\"12\"/> <line x1=\"12\" x2=\"12.01\" y1=\"16\" y2=\"16\"/>",
    "clock": "<circle cx=\"12\" cy=\"12\" r=\"10\"/> <path d=\"M12 6v6l4 2\"/>",
    "external": "<path d=\"M15 3h6v6\"/> <path d=\"M10 14 21 3\"/> <path d=\"M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6\"/>",
    "update": "<circle cx=\"12\" cy=\"12\" r=\"10\"/> <path d=\"m16 12-4-4-4 4\"/> <path d=\"M12 16V8\"/>",
    "sparkles": "<path d=\"M11.017 2.814a1 1 0 0 1 1.966 0l1.051 5.558a2 2 0 0 0 1.594 1.594l5.558 1.051a1 1 0 0 1 0 1.966l-5.558 1.051a2 2 0 0 0-1.594 1.594l-1.051 5.558a1 1 0 0 1-1.966 0l-1.051-5.558a2 2 0 0 0-1.594-1.594l-5.558-1.051a1 1 0 0 1 0-1.966l5.558-1.051a2 2 0 0 0 1.594-1.594z\"/> <path d=\"M20 2v4\"/> <path d=\"M22 4h-4\"/> <circle cx=\"4\" cy=\"20\" r=\"2\"/>",
    "docs": "<path d=\"M12 5v16\"/> <path d=\"M20.001 19A2 2 0 0022 17V5a2 2 0 00-1.999-2L16 3.002A5 5 0 0012 5a5 5 0 00-4-2H4a2 2 0 00-2 2v12a2 2 0 001.999 2H8a5 5 0 014 2 5 5 0 014-2z\"/>",
    "laptop": "<path d=\"M18 5a2 2 0 0 1 2 2v8.526a2 2 0 0 0 .212.897l1.068 2.127a1 1 0 0 1-.9 1.45H3.62a1 1 0 0 1-.9-1.45l1.068-2.127A2 2 0 0 0 4 15.526V7a2 2 0 0 1 2-2z\"/> <path d=\"M20.054 15.987H3.946\"/>",
    "phone": "<rect width=\"14\" height=\"20\" x=\"5\" y=\"2\" rx=\"2\" ry=\"2\"/> <path d=\"M12 18h.01\"/>",
    "server": "<rect width=\"20\" height=\"8\" x=\"2\" y=\"2\" rx=\"2\" ry=\"2\"/> <rect width=\"20\" height=\"8\" x=\"2\" y=\"14\" rx=\"2\" ry=\"2\"/> <line x1=\"6\" x2=\"6.01\" y1=\"6\" y2=\"6\"/> <line x1=\"6\" x2=\"6.01\" y1=\"18\" y2=\"18\"/>",
    "openai": "<rect width=\"20\" height=\"8\" x=\"2\" y=\"2\" rx=\"2\" ry=\"2\"/> <rect width=\"20\" height=\"8\" x=\"2\" y=\"14\" rx=\"2\" ry=\"2\"/> <line x1=\"6\" x2=\"6.01\" y1=\"6\" y2=\"6\"/> <line x1=\"6\" x2=\"6.01\" y1=\"18\" y2=\"18\"/>",
  };
  const BRAND = {
    "claude": "<path d=\"M4.709 15.955l4.72-2.647.08-.23-.08-.128H9.2l-.79-.048-2.698-.073-2.339-.097-2.266-.122-.571-.121L0 11.784l.055-.352.48-.321.686.06 1.52.103 2.278.158 1.652.097 2.449.255h.389l.055-.157-.134-.098-.103-.097-2.358-1.596-2.552-1.688-1.336-.972-.724-.491-.364-.462-.158-1.008.656-.722.881.06.225.061.893.686 1.908 1.476 2.491 1.833.365.304.145-.103.019-.073-.164-.274-1.355-2.446-1.446-2.49-.644-1.032-.17-.619a2.97 2.97 0 01-.104-.729L6.283.134 6.696 0l.996.134.42.364.62 1.414 1.002 2.229 1.555 3.03.456.898.243.832.091.255h.158V9.01l.128-1.706.237-2.095.23-2.695.08-.76.376-.91.747-.492.584.28.48.685-.067.444-.286 1.851-.559 2.903-.364 1.942h.212l.243-.242.985-1.306 1.652-2.064.73-.82.85-.904.547-.431h1.033l.76 1.129-.34 1.166-1.064 1.347-.881 1.142-1.264 1.7-.79 1.36.073.11.188-.02 2.856-.606 1.543-.28 1.841-.315.833.388.091.395-.328.807-1.969.486-2.309.462-3.439.813-.042.03.049.061 1.549.146.662.036h1.622l3.02.225.79.522.474.638-.079.485-1.215.62-1.64-.389-3.829-.91-1.312-.329h-.182v.11l1.093 1.068 2.006 1.81 2.509 2.33.127.578-.322.455-.34-.049-2.205-1.657-.851-.747-1.926-1.62h-.128v.17l.444.649 2.345 3.521.122 1.08-.17.353-.608.213-.668-.122-1.374-1.925-1.415-2.167-1.143-1.943-.14.08-.674 7.254-.316.37-.729.28-.607-.461-.322-.747.322-1.476.389-1.924.315-1.53.286-1.9.17-.632-.012-.042-.14.018-1.434 1.967-2.18 2.945-1.726 1.845-.414.164-.717-.37.067-.662.401-.589 2.388-3.036 1.44-1.882.93-1.086-.006-.158h-.055L4.132 18.56l-1.13.146-.487-.456.061-.746.231-.243 1.908-1.312-.006.006z\"></path>",
    "codex": "<path clip-rule=\"evenodd\" d=\"M8.086.457a6.105 6.105 0 013.046-.415c1.333.153 2.521.72 3.564 1.7a.117.117 0 00.107.029c1.408-.346 2.762-.224 4.061.366l.063.03.154.076c1.357.703 2.33 1.77 2.918 3.198.278.679.418 1.388.421 2.126a5.655 5.655 0 01-.18 1.631.167.167 0 00.04.155 5.982 5.982 0 011.578 2.891c.385 1.901-.01 3.615-1.183 5.14l-.182.22a6.063 6.063 0 01-2.934 1.851.162.162 0 00-.108.102c-.255.736-.511 1.364-.987 1.992-1.199 1.582-2.962 2.462-4.948 2.451-1.583-.008-2.986-.587-4.21-1.736a.145.145 0 00-.14-.032c-.518.167-1.04.191-1.604.185a5.924 5.924 0 01-2.595-.622 6.058 6.058 0 01-2.146-1.781c-.203-.269-.404-.522-.551-.821a7.74 7.74 0 01-.495-1.283 6.11 6.11 0 01-.017-3.064.166.166 0 00.008-.074.115.115 0 00-.037-.064 5.958 5.958 0 01-1.38-2.202 5.196 5.196 0 01-.333-1.589 6.915 6.915 0 01.188-2.132c.45-1.484 1.309-2.648 2.577-3.493.282-.188.55-.334.802-.438.286-.12.573-.22.861-.304a.129.129 0 00.087-.087A6.016 6.016 0 015.635 2.31C6.315 1.464 7.132.846 8.086.457zm-.804 7.85a.848.848 0 00-1.473.842l1.694 2.965-1.688 2.848a.849.849 0 001.46.864l1.94-3.272a.849.849 0 00.007-.854l-1.94-3.393zm5.446 6.24a.849.849 0 000 1.695h4.848a.849.849 0 000-1.696h-4.848z\"></path>",
    "grok": "<path d=\"M9.27 15.29l7.978-5.897c.391-.29.95-.177 1.137.272.98 2.369.542 5.215-1.41 7.169-1.951 1.954-4.667 2.382-7.149 1.406l-2.711 1.257c3.889 2.661 8.611 2.003 11.562-.953 2.341-2.344 3.066-5.539 2.388-8.42l.006.007c-.983-4.232.242-5.924 2.75-9.383.06-.082.12-.164.179-.248l-3.301 3.305v-.01L9.267 15.292M7.623 16.723c-2.792-2.67-2.31-6.801.071-9.184 1.761-1.763 4.647-2.483 7.166-1.425l2.705-1.25a7.808 7.808 0 00-1.829-1A8.975 8.975 0 005.984 5.83c-2.533 2.536-3.33 6.436-1.962 9.764 1.022 2.487-.653 4.246-2.34 6.022-.599.63-1.199 1.259-1.682 1.925l7.62-6.815\"></path>",
    "cursor": "<path d=\"M22.106 5.68L12.5.135a.998.998 0 00-.998 0L1.893 5.68a.84.84 0 00-.419.726v11.186c0 .3.16.577.42.727l9.607 5.547a.999.999 0 00.998 0l9.608-5.547a.84.84 0 00.42-.727V6.407a.84.84 0 00-.42-.726zm-.603 1.176L12.228 22.92c-.063.108-.228.064-.228-.061V12.34a.59.59 0 00-.295-.51l-9.11-5.26c-.107-.062-.063-.228.062-.228h18.55c.264 0 .428.286.296.514z\"></path>",
    "tailscale": "<path d=\"M24 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0zm-9 9a3 3 0 1 1-6 0 3 3 0 0 1 6 0zm0-9a3 3 0 1 1-6 0 3 3 0 0 1 6 0zm6-6a3 3 0 1 1 0-6 3 3 0 0 1 0 6zm0-.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM3 24a3 3 0 1 1 0-6 3 3 0 0 1 0 6zm0-.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zm18 .5a3 3 0 1 1 0-6 3 3 0 0 1 0 6zm0-.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM6 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0zm9-9a3 3 0 1 1-6 0 3 3 0 0 1 6 0zm-3 2.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM6 3a3 3 0 1 1-6 0 3 3 0 0 1 6 0zM3 5.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z\"/>",
    "opencode": "<path d=\"M16 6H8v12h8V6zm4 16H4V2h16v20z\"></path>",
    "google": "<path d=\"M23 12.245c0-.905-.075-1.565-.236-2.25h-10.54v4.083h6.186c-.124 1.014-.797 2.542-2.294 3.569l-.021.136 3.332 2.53.23.022C21.779 18.417 23 15.593 23 12.245z\"></path><path d=\"M12.225 23c3.03 0 5.574-.978 7.433-2.665l-3.542-2.688c-.948.648-2.22 1.1-3.891 1.1a6.745 6.745 0 01-6.386-4.572l-.132.011-3.465 2.628-.045.124C4.043 20.531 7.835 23 12.225 23z\"></path><path d=\"M5.84 14.175A6.65 6.65 0 015.463 12c0-.758.138-1.491.361-2.175l-.006-.147-3.508-2.67-.115.054A10.831 10.831 0 001 12c0 1.772.436 3.447 1.197 4.938l3.642-2.763z\"></path><path d=\"M12.225 5.253c2.108 0 3.529.892 4.34 1.638l3.167-3.031C17.787 2.088 15.255 1 12.225 1 7.834 1 4.043 3.469 2.197 7.062l3.63 2.763a6.77 6.77 0 016.398-4.572z\"></path>",
  };
  // 16px with a 1.2px stroke: 1.8 on Lucide's 24-unit grid.
  const icon = (name, color = "currentColor", size = 16) => {
    if (BRAND[name]) return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="${color}" fill-rule="evenodd" aria-hidden="true">${BRAND[name]}</svg>`;
    return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="${color}" stroke-width="${(1.2 * 24 / size).toFixed(2)}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICON[name] || ""}</svg>`;
  };
  const MARK = {
    next: '<svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.5" fill="rgb(59 155 255 / 28%)"/><circle cx="8" cy="8" r="3.5" fill="#3B9BFF"/></svg>',
    nextNeutral: '<svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="3.5" fill="#E5E5E5"/></svg>',
    active: '<svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="3.5" fill="#4ADE80"/></svg>',
    cooling: '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="#A1A1A1" stroke-width="1.2" stroke-linecap="round" aria-hidden="true"><circle cx="8" cy="8" r="5.5"/><path d="M8 5v3l2 1.5"/></svg>',
    benched: '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="#737373" stroke-width="1.2" stroke-linecap="round" aria-hidden="true"><circle cx="8" cy="8" r="5.5"/><path d="M6.6 6v4M9.4 6v4"/></svg>',
    needs: '<svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.5" fill="rgb(251 191 36 / 22%)"/><circle cx="8" cy="8" r="3.5" fill="#FBBF24"/></svg>',
    stale: '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="#737373" stroke-width="1.2" stroke-dasharray="2.2 2.2" aria-hidden="true"><circle cx="8" cy="8" r="5"/></svg>',
  };
  const SPINNER = '<svg class="spin" width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="8" r="6" stroke="#363636" stroke-width="1.6"/><path d="M8 2a6 6 0 0 1 6 6" stroke="#E5E5E5" stroke-width="1.6" stroke-linecap="round"/></svg>';

  // ---------- HTTP ----------
  class APIError extends Error {
    constructor(status, code, message) { super(message || code || "Request failed"); this.status = status; this.code = code; }
  }
  const TZ = (() => { try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch { return ""; } })();
  async function api(method, path, body) {
    const opts = { method, headers: { Accept: "application/json" }, credentials: "same-origin" };
    if (body !== undefined) { opts.headers["Content-Type"] = "application/json"; opts.body = JSON.stringify(body); }
    let res;
    try { res = await fetch(path, opts); } catch { throw new APIError(0, "offline", "Mainspring didn't answer. It may be restarting"); }
    let data = null;
    try { data = await res.json(); } catch { /* empty */ }
    if (!res.ok) {
      const e = (data && data.error) || {};
      if (res.status === 401 && e.code === "panel_signed_out") window.dispatchEvent(new CustomEvent("ms:signed-out"));
      throw new APIError(res.status, typeof e === "string" ? e : e.code, typeof e === "string" ? e : e.message);
    }
    return data;
  }

  function saveFile(blob, name) {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = name;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  }

  // ---------- toasts (Ding, loaded as a module) ----------
  const T = {
    get t() { return window.dingToast; },
    ok(title, description) { this.t ? this.t.success(title, { description }) : console.info(title); },
    err(title, description, retry) {
      if (!this.t) return console.error(title, description);
      this.t.error(title, { description, action: retry ? { label: "Retry", onClick: () => { retry(); } } : undefined });
    },
    busy(title, description) { return this.t ? this.t.loading(title, { description }) : null; },
    done(id, type, title, description) { if (this.t && id != null) this.t.update(id, { type, title, description }); else if (type === "error") this.err(title, description); else this.ok(title, description); },
  };

  // ---------- WebAuthn ----------
  const b64u = {
    toBuf(s) { s = s.replace(/-/g, "+").replace(/_/g, "/"); while (s.length % 4) s += "="; const b = atob(s); const u = new Uint8Array(b.length); for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i); return u.buffer; },
    fromBuf(buf) { const u = new Uint8Array(buf); let s = ""; for (const c of u) s += String.fromCharCode(c); return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, ""); },
  };
  function creationOptions(pk) {
    if (window.PublicKeyCredential && PublicKeyCredential.parseCreationOptionsFromJSON) return PublicKeyCredential.parseCreationOptionsFromJSON(pk);
    const o = structuredClone(pk);
    o.challenge = b64u.toBuf(o.challenge);
    o.user.id = b64u.toBuf(o.user.id);
    (o.excludeCredentials || []).forEach((c) => { c.id = b64u.toBuf(c.id); });
    return o;
  }
  function requestOptions(pk) {
    if (window.PublicKeyCredential && PublicKeyCredential.parseRequestOptionsFromJSON) return PublicKeyCredential.parseRequestOptionsFromJSON(pk);
    const o = structuredClone(pk);
    o.challenge = b64u.toBuf(o.challenge);
    (o.allowCredentials || []).forEach((c) => { c.id = b64u.toBuf(c.id); });
    return o;
  }
  function credJSON(cred) {
    if (cred.toJSON) return cred.toJSON();
    const r = cred.response, out = { id: cred.id, rawId: b64u.fromBuf(cred.rawId), type: cred.type, response: { clientDataJSON: b64u.fromBuf(r.clientDataJSON) }, clientExtensionResults: cred.getClientExtensionResults() };
    if (r.attestationObject) { out.response.attestationObject = b64u.fromBuf(r.attestationObject); if (r.getTransports) out.response.transports = r.getTransports(); }
    if (r.authenticatorData) { out.response.authenticatorData = b64u.fromBuf(r.authenticatorData); out.response.signature = b64u.fromBuf(r.signature); if (r.userHandle) out.response.userHandle = b64u.fromBuf(r.userHandle); }
    if (cred.authenticatorAttachment) out.authenticatorAttachment = cred.authenticatorAttachment;
    return out;
  }
  function unwrapPK(data) { return data.publicKey && data.publicKey.publicKey ? data.publicKey.publicKey : data.publicKey; }
  async function registerKey(kind, name) {
    const begin = await api("POST", "/api/auth/register/begin", { kind, name });
    const cred = await navigator.credentials.create({ publicKey: creationOptions(unwrapPK(begin)) });
    return api("POST", "/api/auth/register/finish", credJSON(cred));
  }
  async function signInWithKey() {
    const begin = await api("POST", "/api/auth/login/begin");
    const cred = await navigator.credentials.get({ publicKey: requestOptions(unwrapPK(begin)) });
    return api("POST", "/api/auth/login/finish", credJSON(cred));
  }
  const webauthnCancelled = (e) => e && (e.name === "NotAllowedError" || e.name === "AbortError");

  // ---------- reserve lane geometry: now to the end of Sunday ----------
  function laneEnd(now = Date.now()) {
    const d = new Date(now);
    const dow = (d.getDay() + 6) % 7; // Monday = 0
    const end = new Date(d.getFullYear(), d.getMonth(), d.getDate() + (6 - dow) + 1, 0, 0, 0, 0);
    if (end.getTime() - now < 2 * DAY) end.setDate(end.getDate() + 7); // late in the week, show next week too
    return end.getTime();
  }
  function axisDays(now = Date.now()) {
    const end = laneEnd(now), out = [];
    const d = new Date(now); d.setHours(0, 0, 0, 0); d.setDate(d.getDate() + 1);
    while (d.getTime() < end) {
      const start = d.getTime(), next = start + DAY;
      out.push({ label: d.toLocaleDateString("en-GB", { weekday: "short" }), start, mid: (start + Math.min(next, end)) / 2 });
      d.setDate(d.getDate() + 1);
    }
    return { end, days: out };
  }

  const PROVIDERS = {
    claude: { name: "Claude", how: "Sign in with your Claude account in the browser", icon: "claude" },
    codex: { name: "Codex", how: "Sign in with ChatGPT in the browser", icon: "codex" },
    grok: { name: "Grok", how: "Enter a code at x.ai", icon: "grok" },
    cursor: { name: "Cursor", how: "Sign in with Cursor, or paste an API key", icon: "cursor" },
    opencode: { name: "OpenCode Console", how: "Paste a service account key", icon: "opencode" },
    google: { name: "Google", how: "Paste a Gemini API key, to make images with Nano Banana", icon: "google" },
    openai: { name: "OpenAI-compatible", how: "Any /v1 API: OpenRouter, Groq, a local llama.cpp", icon: "openai" },
  };

  // "7 days" → "7-day", "5 hours" → "5-hour"; other labels stay as they are.
  function noun(label) {
    const m = /^(\d+) (day|hour|minute)s?(.*)$/.exec(label || "");
    return m ? `${m[1]}-${m[2]}${m[3]}` : (label || "");
  }
  const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
  // ["5-hour", "7-day"] → "5-hour and 7-day"
  const listOf = (xs) => (xs.length < 2 ? xs[0] || "" : xs.slice(0, -1).join(", ") + " and " + xs[xs.length - 1]);
  // The limits a reset refills, worded for a sentence: "the 5-hour and 7-day limits".
  const refillsText = (labels, fallback) => (labels && labels.length ? `the ${listOf(labels.map(noun))} ${labels.length > 1 ? "limits" : "limit"}` : fallback);
  // A random UUID. crypto.randomUUID needs a secure context, which a plain
  // http address isn't.
  function newRequestId() {
    if (crypto.randomUUID) return crypto.randomUUID();
    const b = crypto.getRandomValues(new Uint8Array(16));
    b[6] = (b[6] & 0x0f) | 0x40; b[8] = (b[8] & 0x3f) | 0x80;
    const h = [...b].map((x) => x.toString(16).padStart(2, "0")).join("");
    return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
  }


  // ---------- screenshot mode ----------
  // Blurs what could identify you or let someone in: account emails, Mainspring
  // and provider keys, this instance's address, the tailnet, its devices and IPs.
  // Under the blur is made-up text of the same shape, so unblurring a screenshot
  // shows nothing real. Only what's drawn changes; Copy still copies the real
  // value.
  const Shot = (() => {
    const RULES = [
      [/[A-Z0-9._%+-]+@[A-Z0-9-]+(?:\.[A-Z0-9-]+)*\.[A-Z]{2,}/gi, 0],
      [/\b(?:sk-ms-|ms-hub-|sk-)[A-Za-z0-9_-]{4,}/g, /^(sk-ms-|ms-hub-|sk-)/],
      [/\b(?:\d{1,3}\.){3}\d{1,3}\b/g, 0],
      [/\bfd7a:115c:a1e0(?::[0-9a-f]{0,4}){1,5}/gi, 0],
      [/\b[a-z0-9-]+\.ts\.net\b/gi, 0],
    ];
    const ATTRS = ["title", "aria-label"];
    const LOOPBACK = /^(localhost|127\.[\d.]+|\[::1\]|::1|0\.0\.0\.0)$/i;
    // A per-browser salt: the made-up text can't be worked back to the real value.
    let salt = localStorage.getItem("ms.screenshotSalt");
    if (!salt) { salt = Math.random().toString(36).slice(2) + Date.now().toString(36); localStorage.setItem("ms.screenshotSalt", salt); }
    let on = false, known = () => [], secrets = [], observer = null;
    const groups = new WeakMap(); // a node we inserted -> { orig, parts }
    const attrs = new WeakMap();  // element -> { [attr]: { orig, masked } }
    const escRe = (v) => v.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

    // The same value always scrambles the same way, so the blur doesn't shimmer
    // when the page redraws. Letters stay letters, digits digits, the rest stays.
    function scramble(v) {
      let h = 2166136261;
      for (const c of salt + v) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
      const rnd = () => { h = Math.imul(h ^ (h >>> 15), 2246822507); h = Math.imul(h ^ (h >>> 13), 3266489909); return ((h ^= h >>> 16) >>> 0) / 4294967296; };
      const L = "abcdefghijklmnopqrstuvwxyz";
      return v.replace(/[a-z]/g, () => L[(rnd() * 26) | 0]).replace(/[A-Z]/g, () => L[(rnd() * 26) | 0].toUpperCase()).replace(/[0-9]/g, () => String((rnd() * 10) | 0));
    }
    // Values only this instance knows (its host, the tailnet's name and devices,
    // OpenAI-compatible base URLs), longest first so a host beats its parts.
    function refreshKnown() {
      secrets = [...new Set(known().filter((v) => v && v.length > 2 && !LOOPBACK.test(v)))].sort((a, b) => b.length - a.length).map((v) => new RegExp(escRe(v), "gi"));
    }
    // The spans of s to hide, as [start, end, kept prefix length], in order and not overlapping.
    function find(s) {
      const hits = [];
      for (const re of secrets) for (const m of s.matchAll(re)) hits.push([m.index, m.index + m[0].length, 0]);
      for (const [re, keep] of RULES) for (const m of s.matchAll(re)) {
        if (/^(127\.|0\.0\.0\.0$)/.test(m[0])) continue;
        hits.push([m.index, m.index + m[0].length, keep ? (m[0].match(keep) || [""])[0].length : 0]);
      }
      hits.sort((a, b) => a[0] - b[0] || b[1] - a[1]);
      const out = [];
      for (const h of hits) if (!out.length || h[0] >= out[out.length - 1][1]) out.push(h);
      return out;
    }
    function maskText(node) {
      const p = node.parentElement;
      if (!p || groups.has(node) || p.closest("script, style, .shot-blur")) return;
      const s = node.data, hits = find(s);
      if (!hits.length) return;
      const parts = [];
      let at = 0;
      for (const [a, b, keep] of hits) {
        if (a + keep > at) parts.push(document.createTextNode(s.slice(at, a + keep)));
        const span = document.createElement("span");
        span.className = "shot-blur";
        span.setAttribute("aria-hidden", "true");
        span.textContent = scramble(s.slice(a + keep, b));
        parts.push(span);
        at = b;
      }
      if (at < s.length) parts.push(document.createTextNode(s.slice(at)));
      const g = { orig: node, parts };
      parts.forEach((n) => groups.set(n, g));
      node.replaceWith(...parts);
    }
    function maskAttr(el, name) {
      const v = el.getAttribute(name);
      if (v == null) return;
      const all = attrs.get(el) || {};
      if (all[name] && v === all[name].masked) return;
      let masked = v;
      for (const [a, b, keep] of find(v).reverse()) masked = masked.slice(0, a + keep) + scramble(v.slice(a + keep, b)) + masked.slice(b);
      all[name] = { orig: v, masked };
      attrs.set(el, all);
      if (masked !== v) el.setAttribute(name, masked);
    }
    function maskTree(root) {
      if (root.nodeType === 3) return maskText(root);
      if (root.nodeType !== 1 || root.closest("script, style, .shot-blur")) return;
      const els = [root, ...root.querySelectorAll("*")];
      els.forEach((el) => ATTRS.forEach((a) => maskAttr(el, a)));
      const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT), list = [];
      for (let n = w.nextNode(); n; n = w.nextNode()) list.push(n);
      list.forEach(maskText);
    }
    function restoreAll() {
      for (const span of document.querySelectorAll(".shot-blur")) {
        const g = groups.get(span);
        if (!g || !g.parts[0].isConnected) continue;
        g.parts[0].before(g.orig);
        g.parts.forEach((n) => { n.remove(); groups.delete(n); });
      }
      for (const el of document.querySelectorAll(ATTRS.map((a) => `[${a}]`).join(","))) {
        const all = attrs.get(el);
        if (!all) continue;
        for (const a in all) if (el.getAttribute(a) === all[a].masked) el.setAttribute(a, all[a].orig);
        attrs.delete(el);
      }
    }
    function onMutations(list) {
      refreshKnown();
      for (const m of list) {
        if (m.type === "characterData") maskText(m.target);
        else if (m.type === "attributes") maskAttr(m.target, m.attributeName);
        else m.addedNodes.forEach((n) => { if (!groups.has(n)) maskTree(n); });
      }
    }
    return {
      get on() { return on; },
      set known(fn) { known = fn; },
      enable() {
        if (on) return;
        on = true;
        document.documentElement.classList.add("screenshot-mode");
        refreshKnown();
        maskTree(document.body);
        observer = new MutationObserver(onMutations);
        observer.observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ATTRS });
      },
      disable() {
        if (!on) return;
        on = false;
        observer.disconnect();
        observer = null;
        document.documentElement.classList.remove("screenshot-mode");
        restoreAll();
      },
    };
  })();

  // ---------- meter ----------
  // The Meter page: a chart of the span (Timeline) over a sortable, drill-down
  // table (Ledger). It's drawn here rather than in Alpine templates because the
  // chart is SVG changed in place while hovering and brushing, and both parts
  // keep hover, focus and scroll across live refreshes. Its state lives in the
  // URL hash, so Back undoes a drill-down and a view can be shared.
  const Meter = (() => {
    const RANGES = [["today", "Today"], ["7d", "7 days"], ["30d", "30 days"], ["90d", "90 days"], ["all", "All"]];
    const DIMS = ["provider", "model", "account", "key", "app"];
    const GROUPS = ["model", "account", "key", "app", "day"];
    const DIM = { model: "Model", account: "Account", key: "Key", app: "App", day: "Day", provider: "Provider" };
    const NOUN = { model: ["model", "models"], account: ["account", "accounts"], key: ["key", "keys"], app: ["app", "apps"], day: ["day", "days"], provider: ["provider", "providers"] };
    // Where a drill-down goes next; a dimension already narrowed to one value is skipped.
    const NEXT = { account: "model", model: "account", key: "model", app: "model", day: "model", provider: "model" };
    const ORDER = ["model", "account", "key", "app", "day", "provider"];
    const METRICS = [["tokens", "Tokens"], ["usd", "Cost"], ["requests", "Requests"]];
    const METRIC_TITLE = { tokens: "Tokens", usd: "API-equivalent cost", requests: "Requests" };
    const UNIT = { tokens: " tokens", usd: "", requests: " requests", errors: " failed" };
    const FOCUS = { usd: "Cost", tokens: "Tokens", requests: "Requests", errors: "Failed" };
    const COLS = [
      { id: "name", sort: "name" },
      { id: "trend" },
      { id: "requests", label: "Requests", sort: "requests" },
      { id: "tokens", label: "Tokens", sort: "tokens" },
      { id: "cache", label: "Cache", sort: "cache", title: "Share of input tokens read from the prompt cache" },
      { id: "errors", label: "Failed", sort: "errors" },
      { id: "latency", label: "Avg latency", short: "Latency", sort: "latency", title: "Average time per request" },
      { id: "usd", label: "API-equivalent cost", short: "Cost", sort: "usd", title: "What these tokens would cost at the API list price, not what you pay" },
      { id: "share", label: "Share", sort: "share" },
      { id: "change", label: "Change", sort: "change" },
    ];
    const SORTS = COLS.filter((c) => c.sort).map((c) => c.sort);
    const PLOT_H = 256, TOP = 12, XLAB = 28, AXIS = 48, SVG_H = TOP + PLOT_H + XLAB;
    const EASE = "cubic-bezier(0.23, 1, 0.32, 1)";
    const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    const WEEKDAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
    const ZERO = { tokens: 0, usd: 0, requests: 0, errors: 0 };

    // ----- days: "YYYY-MM-DD" strings in the instance timezone, done in UTC so DST can't shift them -----
    const parseDay = (s) => new Date(s.slice(0, 10) + "T00:00:00Z");
    const toDay = (d) => `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
    const addDays = (s, n) => { const d = parseDay(s); d.setUTCDate(d.getUTCDate() + n); return toDay(d); };
    const daysIn = (a, b) => Math.round((parseDay(b) - parseDay(a)) / DAY) + 1;
    const weekday = (s) => (parseDay(s).getUTCDay() + 6) % 7;
    const clamp = (v, a, b) => Math.max(a, Math.min(b, v));
    const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
    const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);

    // ----- formatting -----
    let todayStr = "";
    const year = (s) => (s.slice(0, 4) !== (todayStr || s).slice(0, 4) ? " " + s.slice(0, 4) : "");
    const F = {
      day: (s) => { const d = parseDay(s); return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}${year(s)}`; },
      dayLong: (s) => { const d = parseDay(s); return `${WEEKDAYS[weekday(s)]} ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}${year(s)}`; },
      month: (s) => MONTHS[parseDay(s).getUTCMonth()],
      metric: (m, v) => (m === "usd" ? fmt.usd(v) : m === "tokens" ? fmt.tokens(v) : fmt.int(v)),
      axis(m, v) {
        if (!v) return m === "usd" ? "$0" : "0";
        const f = (x, u) => `${Number(x.toFixed(1))}${u}`;
        const short = (n) => (n >= 1e9 ? f(n / 1e9, "B") : n >= 1e6 ? f(n / 1e6, "M") : n >= 1e3 ? f(n / 1e3, "k") : String(Math.round(n * 100) / 100));
        return m === "usd" ? "$" + short(v) : short(v);
      },
      share: (x) => (x <= 0 ? "0%" : x < 0.001 ? "<0.1%" : x < 0.1 ? (x * 100).toFixed(1) + "%" : Math.round(x * 100) + "%"),
      pct1: (x) => (x * 100).toFixed(1) + "%",
      ms: (n) => (n >= 1000 ? (n / 1000).toFixed(1) + " s" : Math.round(n) + " ms"),
      // A change as "+12%" or "−8%", with a real minus sign.
      change(now, before) {
        const d = (now - before) / before, a = Math.abs(d) * 100;
        if (a < 0.5) return "No change";
        const n = a >= 1000 ? fmt.int(Math.round(a)) : a < 10 ? a.toFixed(1) : String(Math.round(a));
        return `${d > 0 ? "+" : "−"}${n}%`;
      },
      points(now, before) {
        const d = (now - before) * 100;
        return Math.abs(d) < 0.05 ? "No change" : `${d > 0 ? "+" : "−"}${Math.abs(d).toFixed(1)} pts`;
      },
    };
    const cacheShare = (t) => (t.input ? t.cache_read / t.input : 0);
    const val = (t, m) => (t ? t[m] || 0 : 0);

    // ----- state -----
    let app = null, root = null, el = {};
    let S = null;          // what the hash asks for
    let M = null, B = null; // the span's response, and the one the chart draws (the range, when a span is brushed inside it)
    let error = "", seq = 0, busy = false, livePending = false;
    const cache = new Map(); // query -> { at, data }; lets brushing reuse the range's response
    const U = { hover: -1, focus: -1, anchor: -1, drag: null, hl: null, active: null, tipFor: null, scrub: null, deferred: false };
    let CD = null, svg = null, rows = [], view = null;
    const cleanups = [];

    // ----- the hash -----
    function parse() {
      const h = location.hash.replace(/^#\/?/, ""), i = h.indexOf("?");
      const p = new URLSearchParams(i >= 0 ? h.slice(i + 1) : "");
      const day = (s) => (/^\d{4}-\d{2}-\d{2}$/.test(s || "") ? s : null);
      const s = {
        range: RANGES.some(([id]) => id === p.get("range")) ? p.get("range") : "30d",
        from: day(p.get("from")), to: day(p.get("to")), filters: [],
        group: ORDER.includes(p.get("group")) ? p.get("group") : "model",
        metric: METRICS.some(([id]) => id === p.get("metric")) ? p.get("metric") : "tokens",
        sort: SORTS.includes(p.get("sort")) ? p.get("sort") : null,
        dir: p.get("dir") === "asc" ? "asc" : "desc",
      };
      if (!s.from || !s.to || s.from > s.to) s.from = s.to = null;
      const seen = new Set();
      // Filters keep the order they were added in: the breadcrumb follows it.
      for (const [k, v] of p) if (DIMS.includes(k) && v && !seen.has(k)) { seen.add(k); s.filters.push({ dim: k, id: v }); }
      return s;
    }
    function hashOf(s) {
      const p = new URLSearchParams();
      p.set("range", s.range);
      if (s.from) { p.set("from", s.from); p.set("to", s.to); }
      for (const f of s.filters) p.set(f.dim, f.id);
      p.set("group", s.group);
      p.set("metric", s.metric);
      if (s.sort) { p.set("sort", s.sort); p.set("dir", s.dir); }
      return "#/meter?" + p.toString();
    }
    const depth = () => (history.state && history.state.meterDepth) || 0;
    // Changing range, grouping, metric or sort replaces the history entry;
    // filters and drill-down steps push one, so Back undoes them.
    function commit(next, { push = false, anim } = {}) {
      if (push) history.pushState({ meterDepth: depth() + 1 }, "", hashOf(next));
      else history.replaceState({ meterDepth: depth() }, "", hashOf(next));
      apply(next, anim);
    }
    const filterQuery = (s) => s.filters.map((f) => `&${f.dim}=${encodeURIComponent(f.id)}`).sort().join("");
    const mainQuery = (s) => (s.from ? `from=${s.from}&to=${s.to}` : `range=${s.range}`) + filterQuery(s);
    const baseQuery = (s) => `range=${s.range}` + filterQuery(s);
    function apply(next, anim) {
      const refetch = !S || mainQuery(next) !== mainQuery(S) || baseQuery(next) !== baseQuery(S);
      S = next;
      if (refetch) load({ anim });
      else render(anim);
    }

    // ----- data -----
    async function get(q, fresh) {
      const hit = cache.get(q);
      if (hit && !fresh && Date.now() - hit.at < 30000) return hit.data;
      const data = await api("GET", "/api/meter?" + q);
      cache.set(q, { at: Date.now(), data });
      if (cache.size > 8) cache.delete(cache.keys().next().value);
      return data;
    }
    // Keeps the last data on screen while the next arrives; a live refresh
    // fetches fresh and redraws without moving anything the user is on.
    async function load({ anim, live } = {}) {
      if (!live || !S) S = parse();
      // New usage makes every cached response stale. Live events come in
      // bursts: while a fetch is out, note it and fetch once more after.
      if (live) {
        cache.clear();
        if (busy) { livePending = true; return; }
      }
      const my = ++seq, mq = mainQuery(S), bq = baseQuery(S);
      busy = true;
      if (root) root.setAttribute("aria-busy", "true");
      try {
        const [m, b] = await Promise.all([get(mq, live), mq === bq ? null : get(bq, live)]);
        if (my !== seq) return;
        M = m; B = b || m; error = "";
      } catch (e) {
        if (my !== seq) return;
        // A background refresh that fails leaves the data on screen; the
        // error only shows when there's nothing to show instead.
        if (!live || !M) error = e.message;
      }
      busy = false;
      if (root) root.removeAttribute("aria-busy");
      render(anim, live);
      if (livePending) { livePending = false; load({ live: true }); }
    }

    // ----- mount -----
    function mount(node, host) {
      unmount(); // a page mounted again (after Lock and sign-in) starts clean, without the old listeners
      app = host;
      root = node;
      if (!S) S = parse();
      root.innerHTML = `
<header class="page-head mt-head">
  <div class="mt-head-l">
    <div class="mt-title-row"><h1 class="page-title">Meter</h1><div class="mt-chips" data-r="chips"></div></div>
    <div class="page-meta" data-r="meta">&nbsp;</div>
  </div>
  <div class="mt-head-r">
    <div class="segmented mt-range" role="group" aria-label="Range" data-r="range"></div>
    <button type="button" class="btn btn-secondary mt-csv" data-r="csv" aria-label="Download this table as CSV"><span>${icon("download")}</span>CSV</button>
    <button type="button" class="btn btn-secondary mt-csv" data-r="share"><span>${icon("image")}</span>Share</button>
  </div>
</header>
<div class="content">
  <div data-r="error" hidden></div>
  <section class="card mt-chart-card" data-r="chartCard" aria-labelledby="mt-ctitle">
    <div class="card-head mt-chart-head">
      <div class="title-row"><span class="card-title" id="mt-ctitle" data-r="ctitle">&nbsp;</span><div class="segmented" role="group" aria-label="Metric" data-r="metric"></div></div>
      <div class="mt-legend" data-r="legend"></div>
    </div>
    <div class="mt-plot" data-r="plot" tabindex="0" role="group" aria-roledescription="chart" aria-describedby="mt-keys"></div>
    <div class="mt-plot-foot"><span data-r="hint"></span><span class="mt-foot-r"><span data-r="keys"></span><span data-r="tz"></span></span></div>
    <span class="sr-only" id="mt-keys">Left and right arrows read each bar. Enter selects it. Shift with an arrow extends the selection. Escape clears it.</span>
    <div class="mt-stats" data-r="stats"></div>
  </section>
  <section class="card mt-ledger" data-r="ledger">
    <div class="mt-bar">
      <button type="button" class="mt-ib" data-r="back" aria-label="Back" title="Back (Backspace)">${icon("back")}</button>
      <nav class="mt-crumbs" aria-label="Drill-down path" data-r="crumbs"></nav>
      <div class="mt-group"><span class="mt-group-k" id="mt-group-k">Group by</span><div class="segmented" role="group" aria-labelledby="mt-group-k" data-r="group"></div></div>
    </div>
    <div class="mt-scroll"><table class="mt-t">
      <caption class="sr-only" data-r="caption"></caption>
      <colgroup>${COLS.map((c) => `<col class="mt-c-${c.id}">`).join("")}</colgroup>
      <thead><tr data-r="thead"></tr></thead>
      <tbody data-r="body"></tbody>
      <tfoot data-r="foot"></tfoot>
    </table></div>
  </section>
  <div class="mt-foot" data-r="footnote"><span>Trend, share and change follow the sorted column. API-equivalent cost is the API list price, not what you pay</span><span><kbd class="mt-kbd">Enter</kbd> opens a row, <kbd class="mt-kbd">Backspace</kbd> goes back</span></div>
</div>
<div class="mt-tip" data-r="tip" role="tooltip" hidden></div>
<div class="sr-only" aria-live="polite" data-r="live"></div>`;
      el = {};
      root.querySelectorAll("[data-r]").forEach((n) => { el[n.dataset.r] = n; });
      wire();
      render();
    }
    function unmount() {
      while (cleanups.length) cleanups.pop()();
      root = null; el = {}; svg = null; CD = null; U.drag = null; U.hover = -1;
    }
    const on = (target, type, fn, opts) => { target.addEventListener(type, fn, opts); cleanups.push(() => target.removeEventListener(type, fn, opts)); };

    // ----- render -----
    function render(anim, live) {
      if (!root) return;
      // A redraw under a brush would drop it; draw once the pointer lets go.
      if (U.drag) { U.deferred = true; return; }
      todayStr = M ? M.today : "";
      el.error.hidden = !error;
      el.error.innerHTML = error ? `<div class="card pane-error"><div><div class="strong">Couldn't load the meter</div><div class="subtle">${esc(error)}</div></div><button type="button" class="btn btn-secondary btn-sm" data-retry>Retry</button></div>` : "";
      el.chartCard.hidden = el.ledger.hidden = el.footnote.hidden = !!error;
      renderControls();
      if (!M) { skeleton(); return; }
      renderHead();
      draw(anim);
      renderLegend();
      renderStats();
      renderLedger(anim, live);
      if (U.hover >= 0 && CD && U.hover < CD.bks.length) showAt(U.hover);
      else if (document.activeElement === el.plot && el.plot.matches(":focus-visible") && U.focus >= 0) showAt(Math.min(U.focus, CD.bks.length - 1));
      // After a drill-down by keyboard, focus lands on the new table's first row.
      if (U.focusAfter) { U.focusAfter = false; focusRow(U.active); }
    }
    function skeleton() {
      el.meta.innerHTML = "&nbsp;";
      el.plot.innerHTML = `<div class="mt-skel mt-skel-plot"></div>`;
      el.legend.innerHTML = `<span class="mt-skel mt-skel-line"></span>`;
      el.stats.innerHTML = Array.from({ length: 5 }, () => `<div class="mt-stat"><div class="mt-skel mt-skel-k"></div><div class="mt-skel mt-skel-v"></div></div>`).join("");
      el.body.innerHTML = Array.from({ length: 6 }, () => `<tr class="mt-skel-row"><td colspan="${COLS.length}"><div class="mt-skel mt-skel-line"></div></td></tr>`).join("");
      el.foot.innerHTML = "";
      el.crumbs.innerHTML = "";
      el.csv.disabled = el.share.disabled = true;
    }

    // The range, metric and group controls draw from the hash alone, so they answer at once.
    function renderControls() {
      el.range.innerHTML = RANGES.map(([id, label]) => {
        const pressed = !S.from && S.range === id;
        return `<button type="button" data-range="${id}" aria-pressed="${pressed}"${S.from && S.range === id ? " data-base" : ""}>${label}</button>`;
      }).join("") + (S.from ? `<button type="button" class="mt-custom" data-clear-span aria-pressed="true" aria-label="Clear the span, ${esc(spanWords(S.from, S.to))}">${esc(spanWords(S.from, S.to))}${icon("close")}</button>` : "");
      el.metric.innerHTML = METRICS.map(([id, label]) => `<button type="button" data-metric="${id}" aria-pressed="${S.metric === id}">${label}</button>`).join("");
      const groups = GROUPS.concat(S.group === "provider" || (M && M.groups.provider.length > 1) ? ["provider"] : []);
      el.group.innerHTML = groups.map((g) => `<button type="button" data-group="${g}" aria-pressed="${S.group === g}">${DIM[g]}</button>`).join("");
      el.back.disabled = depth() === 0;
    }

    const spanWords = (from, to) => (from === to ? (from === todayStr ? "Today" : F.dayLong(from)) : `${F.day(from)} to ${F.day(to)}`);
    function renderHead() {
      el.chips.innerHTML = S.filters.map((f) => {
        const label = filterLabel(f);
        return `<button type="button" class="mt-chip" data-chip="${f.dim}" aria-label="Remove filter: ${DIM[f.dim]} ${esc(label)}"><span class="k">${DIM[f.dim]}</span><span class="v${f.dim === "model" ? " mono" : ""}">${esc(label)}</span>${icon("close")}</button>`;
      }).join("");
      let meta;
      const days = daysIn(M.from, M.to);
      if (S.from) meta = days === 1 ? (M.from === M.today ? "Today so far" : F.dayLong(M.from)) : `${F.day(M.from)} to ${F.day(M.to)}, ${days} days${M.to === M.today ? ", today so far" : ""}`;
      else if (S.range === "today") meta = "Today so far";
      else if (S.range === "all") meta = `Since ${F.day(M.from)}`;
      else if (M.from < M.first_day) meta = `Since ${F.day(M.first_day)}, the first day on record`;
      else meta = `${F.day(M.from)} to ${F.day(M.to)}, today so far`;
      el.meta.textContent = meta;
      el.csv.disabled = !M.totals.requests;
      el.share.disabled = false;
    }
    function filterLabel(f) {
      const hit = M && M.filters.find((x) => x.dim === f.dim && x.id === f.id);
      return hit ? hit.label : f.id === "none" ? `No ${f.dim}` : f.id;
    }

    // ----- chart -----
    // The instance's current hour, for today's hour bars.
    function nowHour(R) {
      try { return +new Intl.DateTimeFormat("en-GB", { hour: "2-digit", hourCycle: "h23", timeZone: R.tz || "UTC" }).format(R.now); }
      catch { return new Date(R.now).getHours(); }
    }
    function chartData() {
      // The chart shows the range with the brushed span marked on it, unless the
      // span lies outside the range (a hand-edited link): then it shows the span.
      const R = S.from && B && S.from >= B.from && S.to <= B.to ? B : M;
      const mode = R.bucket;
      const hourNow = mode === "hour" && R.from === R.today ? nowHour(R) : null;
      const bks = R.series.map((b) => {
        let from = b.start.slice(0, 10), to = from;
        if (mode === "week") { from = b.start < R.from ? R.from : b.start; const end = addDays(b.start, 6); to = end > R.to ? R.to : end; }
        const hour = mode === "hour" ? +b.start.slice(11) : null;
        const partial = mode === "hour" ? hour === hourNow : from <= R.today && to >= R.today;
        const future = mode === "hour" ? (hourNow == null ? R.from > R.today : hour > hourNow) : from > R.today;
        return { start: b.start, from, to, hour, partial, future, tot: b.totals, slots: R.chart_models.map((m) => b.models[m] || ZERO) };
      });
      const slots = R.chart_models.map((name, i) => ({ name, other: name === "other", k: i }));
      return { R, mode, bks, slots, hourNow };
    }
    const roundTop = (x, y, w, h, r) => {
      r = Math.min(r, h, w / 2);
      return `M${x},${y + h}V${y + r}Q${x},${y} ${x + r},${y}H${x + w - r}Q${x + w},${y} ${x + w},${y + r}V${y + h}Z`;
    };
    function niceTop(max) {
      if (!max) return 1;
      const p = Math.pow(10, Math.floor(Math.log10(max)));
      return [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].find((s) => s * p >= max) * p;
    }
    function draw(anim) {
      const W = el.plot.clientWidth;
      if (!W) return;
      const prev = CD;
      CD = chartData();
      const m = S.metric, n = CD.bks.length;
      const vals = CD.bks.map((b) => val(b.tot, m));
      const top = niceTop(Math.max(...vals, 0));
      const slot = (W - AXIS) / n;
      const bw = clamp(slot * (n > 40 ? 0.78 : 0.62), 2, 44);
      const base = TOP + PLOT_H;
      const y = (v) => base - (v / top) * PLOT_H;
      const r = Math.min(3, bw / 2);
      Object.assign(CD, { W, slot, bw, top, y, heights: [] });

      let grid = "";
      [0, top / 2, top].forEach((v, k) => {
        const yy = Math.round(y(v)) + 0.5;
        grid += `<line class="mt-grid${k ? "" : " base"}" x1="${AXIS}" x2="${W}" y1="${yy}" y2="${yy}"/><text class="mt-axis" x="${AXIS - 10}" y="${yy + 4}" text-anchor="end">${F.axis(m, v)}</text>`;
      });
      let bars = "";
      CD.bks.forEach((b, i) => {
        const x = AXIS + slot * i + (slot - bw) / 2;
        const segs = b.slots.map((s, k) => ({ k, h: (val(s, m) / top) * PLOT_H })).filter((s) => s.h > 0);
        let acc = 0, parts = "";
        segs.forEach((s, j) => {
          const isTop = j === segs.length - 1;
          let yy = base - acc - s.h, h = s.h;
          if (!isTop && h >= 3) { yy += 1; h -= 1; } // a hairline gap between stacked models
          parts += isTop
            ? `<path class="mt-seg mt-s${s.k}" data-s="${s.k}" d="${roundTop(x, yy, bw, h, r)}"/>`
            : `<rect class="mt-seg mt-s${s.k}" data-s="${s.k}" x="${x}" y="${yy}" width="${bw}" height="${h}"/>`;
          acc += s.h;
        });
        if (b.partial && acc > 0) parts += `<path d="${roundTop(x, base - acc, bw, acc, r)}" fill="url(#mt-hatch)" pointer-events="none"/>`;
        CD.heights[i] = acc;
        bars += `<g class="mt-col" data-i="${i}">${parts}</g>`;
      });
      let labels = "";
      if (CD.mode === "hour") {
        CD.bks.forEach((b, i) => { if (!(b.hour % 3)) labels += `<text class="mt-xlab" x="${AXIS + slot * i + slot / 2}" y="${base + 18}" text-anchor="middle">${pad(b.hour)}:00</text>`; });
      } else {
        const k = Math.max(1, Math.ceil((CD.mode === "week" ? 52 : 40) / slot));
        let prevMonth = null;
        CD.bks.forEach((b, i) => {
          if ((n - 1 - i) % k) return;
          const cx = AXIS + slot * i + slot / 2;
          if (CD.mode === "day" && b.from === CD.R.today) {
            labels += `<text class="mt-xlab today" x="${Math.min(cx, W - 18)}" y="${base + 18}" text-anchor="middle">Today</text>`;
            return;
          }
          const mo = F.month(b.from), day = F.day(b.from);
          const txt = CD.mode === "week" || mo !== prevMonth ? day : day.split(" ")[0];
          prevMonth = mo;
          labels += `<text class="mt-xlab" x="${cx}" y="${base + 18}" text-anchor="middle">${txt}</text>`;
        });
      }
      const empty = vals.every((v) => !v) ? `<text class="mt-empty" x="${AXIS + (W - AXIS) / 2}" y="${TOP + PLOT_H / 2}" text-anchor="middle">No usage in this span</text>` : "";
      el.plot.dataset.mode = CD.mode;
      el.plot.innerHTML = `<svg class="mt-svg" width="${W}" height="${SVG_H}" viewBox="0 0 ${W} ${SVG_H}" aria-hidden="true">
<defs><pattern id="mt-hatch" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect class="mt-hatch" width="1.6" height="4"/></pattern></defs>
${grid}
<rect class="mt-hover" data-r="hov" x="0" y="${TOP}" width="0" height="${PLOT_H}" rx="6" opacity="0"/>
<rect class="mt-band" data-r="band" x="0" y="${TOP}" width="0" height="${PLOT_H}" display="none"/>
<g class="mt-bars">${bars}</g>
<g data-r="edges" display="none"><line class="mt-edge" data-e="a" y1="${TOP}" y2="${base}"/><line class="mt-edge" data-e="b" y1="${TOP}" y2="${base}"/><rect class="mt-handle" data-e="ha" width="4" height="20" rx="2" y="${TOP + PLOT_H / 2 - 10}"/><rect class="mt-handle" data-e="hb" width="4" height="20" rx="2" y="${TOP + PLOT_H / 2 - 10}"/></g>
${labels}${empty}
</svg>`;
      svg = el.plot.firstElementChild;
      const sel = selIdx();
      setBand(sel ? sel[0] : -1, sel ? sel[1] : -1);
      applyHl();
      let peak = -1;
      vals.forEach((v, i) => { if (v && (peak < 0 || v > vals[peak])) peak = i; });
      el.plot.setAttribute("aria-label", `${METRIC_TITLE[m]} per ${CD.mode}, ${spanWords(CD.R.from, CD.R.to)}.` + (peak >= 0 ? ` Highest ${bucketName(peak)} at ${F.metric(m, vals[peak])}${UNIT[m]}.` : " No usage."));
      // Same buckets with new heights grow from the old ones; anything else crossfades.
      if (anim && prev && svg) {
        if (anim === "morph" && !reduced() && prev.mode === CD.mode && prev.heights.length === n) {
          svg.querySelectorAll(".mt-col").forEach((c) => {
            const i = +c.dataset.i, nh = CD.heights[i], oh = prev.heights[i];
            if (nh > 0.5 && Math.abs(nh - oh) > 0.5) c.animate([{ transform: `scaleY(${Math.min(oh / nh, PLOT_H / nh)})` }, { transform: "scaleY(1)" }], { duration: 180, easing: EASE });
          });
        } else {
          svg.querySelector(".mt-bars").animate([{ opacity: 0.25 }, { opacity: 1 }], { duration: 180, easing: EASE });
        }
      }
    }
    function bucketName(i) {
      const b = CD.bks[i];
      if (CD.mode === "hour") return `${pad(b.hour)}:00 to ${pad((b.hour + 1) % 24)}:00`;
      if (CD.mode === "week") return `${F.day(b.from)} to ${F.day(b.to)}`;
      return b.from === CD.R.today ? `Today, ${F.dayLong(b.from)}` : F.dayLong(b.from);
    }
    // The bars the brushed span covers, when the chart shows a wider range.
    function selIdx() {
      if (!S.from || !CD || CD.mode === "hour" || CD.R === M) return null;
      let a = -1, b = -1;
      CD.bks.forEach((k, i) => { if (k.to >= S.from && k.from <= S.to) { if (a < 0) a = i; b = i; } });
      return a < 0 ? null : [a, b];
    }
    function setBand(a, b) {
      if (!svg) return;
      const band = svg.querySelector('[data-r="band"]'), edges = svg.querySelector('[data-r="edges"]');
      if (a < 0) {
        band.setAttribute("display", "none");
        edges.setAttribute("display", "none");
        svg.querySelectorAll(".mt-col").forEach((c) => c.classList.remove("mt-out"));
        return;
      }
      const xa = AXIS + CD.slot * a, xb = AXIS + CD.slot * (b + 1);
      band.setAttribute("x", xa);
      band.setAttribute("width", xb - xa);
      band.removeAttribute("display");
      edges.removeAttribute("display");
      const ea = Math.round(xa) + 0.5, eb = Math.round(xb) - 0.5;
      const set = (e, attrs) => { const n = edges.querySelector(`[data-e="${e}"]`); for (const k in attrs) n.setAttribute(k, attrs[k]); };
      set("a", { x1: ea, x2: ea });
      set("b", { x1: eb, x2: eb });
      set("ha", { x: ea - 2 });
      set("hb", { x: eb - 2 });
      svg.querySelectorAll(".mt-col").forEach((c) => { const i = +c.dataset.i; c.classList.toggle("mt-out", i < a || i > b); });
    }
    function applyHl() {
      if (!svg) return;
      if (U.hl != null && CD.mode !== "hour") svg.dataset.hl = U.hl;
      else svg.removeAttribute("data-hl");
    }
    function renderLegend() {
      el.ctitle.textContent = `${METRIC_TITLE[S.metric]} per ${CD.mode}`;
      const picked = (S.filters.find((f) => f.dim === "model") || {}).id;
      const others = CD.R.groups.model.filter((r) => r.totals.requests > 0).map((r) => r.id).filter((id) => !CD.R.chart_models.includes(id));
      el.legend.innerHTML = CD.slots.length ? CD.slots.map((s) => s.other
        ? `<span class="mt-leg" data-slot="${s.k}" title="${esc(others.join(", "))}"><i class="legend-dot mt-dot-s${s.k}"></i>Other</span>`
        : `<button type="button" class="mt-leg" data-slot="${s.k}" aria-pressed="${picked === s.name}" aria-label="${esc(s.name)}, filter to this model"><i class="legend-dot mt-dot-s${s.k}"></i><span class="mono">${esc(s.name)}</span></button>`).join("")
        : `<span class="mt-leg-key">No models in this span</span>`;
      el.keys.innerHTML = CD.bks.some((b) => b.partial) ? `<span class="mt-leg-key"><i class="mt-sw-hatch"></i>${CD.mode === "hour" ? "This hour so far" : "Today so far"}</span>` : "";
      if (CD.mode === "hour") el.hint.textContent = "Pick a longer range to select days";
      else el.hint.textContent = selIdx() ? "Drag the edges or across the bars to change the span, Esc clears it" : "Drag across the bars to select a span, or click one bar";
      el.tz.textContent = `${CD.mode === "hour" ? "Hours" : "Days"} in ${CD.R.tz || "UTC"}`;
    }

    // ----- tooltip -----
    function placeTip(left, right, top) {
      const tip = el.tip;
      tip.hidden = false;
      const tw = tip.offsetWidth, th = tip.offsetHeight;
      let x = right + 10;
      if (x + tw > innerWidth - 8) x = left - 10 - tw;
      x = clamp(x, 8, innerWidth - tw - 8);
      const yy = clamp(top, 8, innerHeight - th - 8);
      tip.style.transform = `translate(${Math.round(x)}px, ${Math.round(yy)}px)`;
    }
    function hideTip() {
      if (el.tip) el.tip.hidden = true;
      U.tipFor = null;
      if (U.scrub) { U.scrub.classList.remove("scrub"); U.scrub = null; }
    }
    function chartTip(i) {
      const b = CD.bks[i], m = S.metric, tot = val(b.tot, m);
      const head = CD.mode === "day" && b.from === CD.R.today ? `Today <span class="muted">so far</span>` : `${bucketName(i)}${b.partial ? ` <span class="muted">so far</span>` : ""}`;
      let rows = "";
      if (tot) CD.slots.forEach((s) => {
        const v = val(b.slots[s.k], m);
        if (!v) return;
        const lit = U.hl === s.k ? " on" : "";
        rows += `<i class="legend-dot mt-dot-s${s.k}"></i><span class="${s.other ? "" : "mono "}ellipsis${lit}">${esc(s.other ? "Other" : s.name)}</span><span class="num${lit}">${F.metric(m, v)}</span><span class="num muted">${F.share(v / tot)}</span>`;
      });
      return `<div class="mt-tip-head"><span>${head}</span><span class="num">${tot ? F.metric(m, tot) + UNIT[m] : "No usage"}</span></div>${rows ? `<div class="mt-tip-rows">${rows}</div>` : ""}`;
    }
    function showAt(i) {
      if (!CD || !svg || i < 0 || i >= CD.bks.length) return hideHover();
      const hov = svg.querySelector('[data-r="hov"]');
      hov.setAttribute("x", AXIS + CD.slot * i + 1);
      hov.setAttribute("width", Math.max(0, CD.slot - 2));
      hov.setAttribute("opacity", "1");
      if (CD.bks[i].future) { hideTip(); return; }
      el.tip.innerHTML = chartTip(i);
      U.tipFor = "chart";
      const r = svg.getBoundingClientRect();
      placeTip(r.left + AXIS + CD.slot * i, r.left + AXIS + CD.slot * (i + 1), r.top + TOP);
    }
    function hideHover() {
      if (U.tipFor === "chart") hideTip();
      if (svg) svg.querySelector('[data-r="hov"]').setAttribute("opacity", "0");
    }
    function brushTip(a, b) {
      const from = CD.bks[a].from, to = CD.bks[b].to, m = S.metric;
      let tot = 0;
      for (let i = a; i <= b; i++) tot += val(CD.bks[i].tot, m);
      const days = daysIn(from, to);
      el.tip.innerHTML = `<div class="mt-tip-head"><span>${spanWords(from, to)}</span><span class="num">${F.metric(m, tot)}${UNIT[m]}</span></div><div class="mt-tip-foot"><span>${fmt.plural(days, "day", "days")}</span><span>Release to select</span></div>`;
      U.tipFor = "chart";
      const r = svg.getBoundingClientRect();
      placeTip(r.left + AXIS + CD.slot * a, r.left + AXIS + CD.slot * (b + 1), r.top + TOP);
    }

    // ----- chart: pointer and keyboard -----
    function idxAt(clientX, clampIt) {
      const r = svg.getBoundingClientRect(), x = clientX - r.left - AXIS, i = Math.floor(x / CD.slot);
      if (clampIt) return clamp(i, 0, CD.bks.length - 1);
      return x < 0 || i >= CD.bks.length ? -1 : i;
    }
    function edgeAt(clientX) {
      const sel = selIdx();
      if (!sel) return null;
      const x = clientX - svg.getBoundingClientRect().left;
      if (Math.abs(x - (AXIS + CD.slot * sel[0])) <= 6) return { anchor: sel[1] };
      if (Math.abs(x - (AXIS + CD.slot * (sel[1] + 1))) <= 6) return { anchor: sel[0] };
      return null;
    }
    function selectIdx(a, b) {
      // Brushing the whole range is the range itself.
      const whole = a === 0 && b === CD.bks.length - 1;
      if (whole && CD.R === M && !S.from) return;
      commit(whole && CD.R !== M ? { ...S, from: null, to: null } : { ...S, from: CD.bks[a].from, to: CD.bks[b].to }, { anim: "morph" });
    }
    function toggleIdx(i) {
      const b = CD.bks[i];
      if (S.from === b.from && S.to === b.to) commit({ ...S, from: null, to: null }, { anim: "morph" });
      else commit({ ...S, from: b.from, to: b.to }, { anim: "morph" });
    }
    function clearSpan() {
      if (!S.from) return;
      U.anchor = -1;
      commit({ ...S, from: null, to: null }, { anim: "morph" });
      el.live.textContent = "Span cleared";
    }
    const lastIdx = () => (CD.mode === "hour" ? Math.max(0, CD.hourNow ?? 23) : CD.bks.length - 1);
    const defaultFocus = () => { const s = selIdx(); return s ? s[1] : lastIdx(); };
    function announce(i) {
      const b = CD.bks[i], m = S.metric, v = val(b.tot, m);
      el.live.textContent = `${bucketName(i)}${b.partial ? ", so far" : ""}: ${v ? F.metric(m, v) + UNIT[m] : "no usage"}`;
    }
    function wireChart() {
      const plot = el.plot;
      on(plot, "pointerdown", (e) => {
        if (e.button !== 0 || !CD || !svg || CD.mode === "hour") return;
        const i = idxAt(e.clientX, false), edge = edgeAt(e.clientX);
        if (i < 0 && !edge) return;
        U.drag = { anchor: edge ? edge.anchor : i, cur: edge ? idxAt(e.clientX, true) : i, x0: e.clientX, moved: !!edge };
        plot.setPointerCapture(e.pointerId);
      });
      on(plot, "pointermove", (e) => {
        if (!CD || !svg) return;
        const d = U.drag;
        if (d) {
          if (!d.moved && Math.abs(e.clientX - d.x0) < 4) return;
          d.moved = true;
          d.cur = idxAt(e.clientX, true);
          const a = Math.min(d.anchor, d.cur), b = Math.max(d.anchor, d.cur);
          setBand(a, b);
          svg.querySelector('[data-r="hov"]').setAttribute("opacity", "0");
          brushTip(a, b);
          return;
        }
        if (e.pointerType !== "mouse") return;
        if (edgeAt(e.clientX)) plot.dataset.edge = ""; else delete plot.dataset.edge;
        const i = idxAt(e.clientX, false);
        U.hover = i;
        if (i < 0) hideHover(); else showAt(i);
      });
      on(plot, "pointerup", (e) => {
        const d = U.drag;
        if (!d) return;
        U.drag = null;
        if (plot.hasPointerCapture(e.pointerId)) plot.releasePointerCapture(e.pointerId);
        U.focus = d.cur;
        U.anchor = -1;
        const was = U.deferred;
        U.deferred = false;
        // The tooltip follows the pointer, not the bar the drag started on.
        if (e.pointerType === "mouse") U.hover = idxAt(e.clientX, false);
        if (d.moved) selectIdx(Math.min(d.anchor, d.cur), Math.max(d.anchor, d.cur));
        else toggleIdx(d.cur);
        if (was) render();
        else if (U.hover >= 0) showAt(U.hover); else hideHover();
      });
      on(plot, "pointercancel", () => {
        if (!U.drag) return;
        U.drag = null;
        if (U.deferred) { U.deferred = false; render(); return; }
        const sel = selIdx();
        setBand(sel ? sel[0] : -1, sel ? sel[1] : -1);
        hideHover();
      });
      on(plot, "pointerleave", () => {
        if (U.drag) return;
        U.hover = -1;
        delete plot.dataset.edge;
        if (plot.matches(":focus-visible") && U.focus >= 0) showAt(U.focus); else hideHover();
      });
      on(plot, "keydown", (e) => {
        if (!CD) return;
        const k = e.key;
        const i = U.focus < 0 ? defaultFocus() : U.focus;
        if (k === "ArrowLeft" || k === "ArrowRight" || k === "Home" || k === "End") {
          e.preventDefault();
          const ni = k === "Home" ? 0 : k === "End" ? lastIdx() : clamp(i + (k === "ArrowRight" ? 1 : -1), 0, lastIdx());
          if (e.shiftKey && CD.mode !== "hour") {
            if (U.anchor < 0) U.anchor = i;
            U.focus = ni;
            selectIdx(Math.min(U.anchor, ni), Math.max(U.anchor, ni));
          } else {
            U.anchor = -1;
            U.focus = ni;
          }
          showAt(U.focus);
          announce(U.focus);
        } else if ((k === "Enter" || k === " ") && CD.mode !== "hour") {
          e.preventDefault();
          U.focus = i;
          toggleIdx(i);
          el.live.textContent = S.from ? `Selected ${spanWords(S.from, S.to)}` : "Span cleared";
        } else if (k === "Escape" && S.from) {
          e.stopPropagation();
          clearSpan();
        }
      });
      on(plot, "focus", () => {
        if (!plot.matches(":focus-visible") || !CD) return;
        if (U.focus < 0) U.focus = defaultFocus();
        showAt(U.focus);
        announce(U.focus);
      });
      on(plot, "blur", () => { if (U.hover < 0) hideHover(); });
      // Legend: hovering a model lights its bars, clicking filters to it.
      on(el.legend, "pointerover", (e) => {
        const l = e.pointerType === "mouse" && e.target.closest(".mt-leg");
        if (l) { U.hl = +l.dataset.slot; applyHl(); }
      });
      on(el.legend, "pointerout", (e) => {
        const l = e.target.closest(".mt-leg");
        if (l && !l.contains(e.relatedTarget)) { U.hl = null; applyHl(); }
      });
      on(el.legend, "focusin", (e) => { const l = e.target.closest(".mt-leg"); if (l) { U.hl = +l.dataset.slot; applyHl(); } });
      on(el.legend, "focusout", () => { U.hl = null; applyHl(); });
      on(el.legend, "click", (e) => {
        const l = e.target.closest("button.mt-leg");
        if (l) addFilter("model", CD.slots[+l.dataset.slot].name, S.group === "model" ? "account" : S.group);
      });
    }

    // ----- stats -----
    function renderStats() {
      const cur = M.totals, prev = M.previous, days = daysIn(M.from, M.to);
      const todayOnly = M.from === M.today && M.to === M.today;
      let line;
      if (prev) {
        // While today runs, the span before is counted up to the same time of day.
        const y = prev.totals;
        const label = todayOnly ? "vs yesterday at this time" : days === 1 ? `vs ${F.dayLong(prev.from)}` : `vs previous ${days} days`;
        line = (k) => {
          if (k === "cache") return `${F.points(cacheShare(cur), cacheShare(y))} ${label}`;
          if (!y[k]) return cur[k] ? (todayOnly ? "None yesterday by this time" : `None in the ${days === 1 ? "day" : "days"} before`) : `No change ${label}`;
          return `${F.change(cur[k], y[k])} ${label}`;
        };
      } else {
        // Nothing earlier to compare: say something useful instead.
        line = (k) => {
          if (k === "cache") return cur.input ? `Of ${fmt.tokens(cur.input)} input tokens` : "No input tokens";
          if (k === "errors") return cur.requests ? `Of ${fmt.plural(cur.requests, "request", "requests")}` : "No earlier data to compare";
          const avg = k === "usd" ? cur[k] / days : Math.round(cur[k] / days);
          return days > 1 ? `${F.metric(k, avg)} a day on average` : "No earlier data to compare";
        };
      }
      const errPct = cur.requests ? cur.errors / cur.requests : 0;
      const items = [
        { k: "Tokens", v: fmt.tokens(cur.tokens), s: line("tokens") },
        { k: "Requests", v: fmt.int(cur.requests), s: line("requests") },
        { k: "API-equivalent cost", v: fmt.usd(cur.usd), s: line("usd"), title: "What these tokens would cost at API list prices, not what you pay" },
        { k: "Cache read share", v: cur.input ? F.pct1(cacheShare(cur)) : "None", s: line("cache"), title: "Share of input tokens read from the prompt cache" },
        { k: "Failed requests", v: fmt.int(cur.errors), extra: cur.errors ? (errPct < 0.001 ? "<0.1%" : F.pct1(errPct)) : "", s: line("errors") },
      ];
      el.stats.innerHTML = items.map((it) => `<div class="mt-stat"><div class="k"${it.title ? ` title="${it.title}"` : ""}>${it.k}</div><div class="v">${it.v}${it.extra ? `<small>${it.extra}</small>` : ""}</div><div class="s">${esc(it.s)}</div></div>`).join("");
    }

    // ----- ledger -----
    const focusKey = () => (FOCUS[S.sort] ? S.sort : "usd");
    const sortSpec = () => (S.sort ? { key: S.sort, dir: S.dir } : S.group === "day" ? { key: "name", dir: "desc" } : { key: "usd", dir: "desc" });
    const used = () => new Set(S.filters.map((f) => f.dim));
    // The next useful grouping after narrowing to these filters.
    function nextAfter(filters, from) {
      const taken = new Set(filters.map((f) => f.dim));
      const n = NEXT[from];
      if (n && !taken.has(n)) return n;
      return ORDER.find((d) => d !== "day" && d !== from && !taken.has(d) && GROUPS.includes(d)) || null;
    }
    function changeOf(t, p, k) {
      if (!p) return null;
      const now = val(t, k), before = val(p, k);
      if (!before && !now) return { k: "flat" };
      if (!before) return { k: "new" };
      return { k: "pct", v: (now - before) / before, before };
    }
    function changeHTML(d) {
      if (!d) return `<span class="mt-na">–</span>`;
      if (d.k === "flat" || (d.k === "pct" && Math.abs(d.v) < 0.0005)) return `<span class="mt-flat">0%</span>`;
      if (d.k === "new") return `<span class="mt-up">New</span>`;
      const a = Math.abs(d.v * 100), n = a >= 10 ? fmt.int(Math.round(a)) : a.toFixed(1);
      return d.v > 0 ? `<span class="mt-up">+${n}%</span>` : `<span class="mt-down">−${n}%</span>`;
    }
    function spark(values, partialLast) {
      const w = 96, h = 20, p = 2, n = values.length;
      if (!n) return "";
      const max = Math.max(...values, 0);
      const step = n > 1 ? (w - p * 2) / (n - 1) : 0;
      const pts = values.map((v, i) => [n > 1 ? p + i * step : w - p, max ? h - p - (v / max) * (h - p * 2) : h - p]);
      const d = (ps) => ps.map((q, i) => `${i ? "L" : "M"}${q[0].toFixed(1)},${q[1].toFixed(1)}`).join("");
      const flat = max ? "" : " flat";
      const cut = partialLast && n > 1 ? n - 1 : n;
      const solid = cut > 1 ? `<path class="l${flat}" d="${d(pts.slice(0, cut))}"/>` : "";
      const dash = partialLast && n > 1 ? `<path class="l${flat}" stroke-dasharray="1.5 2.5" d="${d(pts.slice(n - 2))}"/>` : "";
      const last = pts[n - 1];
      return `<svg class="mt-spark" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" aria-hidden="true">${solid}${dash}<circle class="e" cx="${last[0].toFixed(1)}" cy="${last[1].toFixed(1)}" r="1.75"/><circle class="h" r="2.5" cx="0" cy="0"/></svg>`;
    }
    function ledgerView() {
      const g = S.group, k = focusKey();
      const list = (M.groups[g] || []).slice();
      // Hour trends stop at the current hour, so a running day doesn't drop to zero.
      const R = M, hourNow = R.bucket === "hour" && R.from === R.today ? nowHour(R) : null;
      const cutTrend = (tr) => (tr && hourNow != null ? tr.slice(0, hourNow + 1) : tr);
      const lastPartial = R.bucket === "hour" ? hourNow != null : R.series.length > 0 && R.series[R.series.length - 1].start <= R.today && R.to >= R.today;
      const sum = { requests: 0, input: 0, uncached: 0, cache_read: 0, cache_write: 0, output: 0, tokens: 0, usd: 0, errors: 0, avg_latency_ms: 0 };
      let lat = 0, havePrev = false;
      const prevSum = { ...sum };
      const trendSum = R.series.map(() => ({ ...ZERO }));
      for (const r of list) {
        for (const f in sum) if (f !== "avg_latency_ms") sum[f] += r.totals[f];
        lat += r.totals.avg_latency_ms * r.totals.requests;
        if (r.previous) { havePrev = true; for (const f in prevSum) if (f !== "avg_latency_ms") prevSum[f] += r.previous[f]; }
        if (r.trend) r.trend.forEach((p, i) => { for (const f in ZERO) trendSum[i][f] += p[f]; });
      }
      sum.avg_latency_ms = sum.requests ? lat / sum.requests : 0;
      const total = val(sum, k);
      const picked = (S.filters.find((f) => f.dim === g) || {}).id;
      const isDay = g === "day";
      const drillable = (r) => r.totals.requests > 0 && (isDay ? R.bucket !== "hour" && !!nextAfter(S.filters, "day") : !!nextAfter(S.filters.filter((f) => f.dim !== g).concat({ dim: g, id: r.id }), g));
      // The API compares a running span, day or hour with the one before up
      // to the same time, so every row can show its change.
      const items = list.map((r) => {
        const today = isDay && R.bucket !== "hour" && r.id <= R.today && (R.bucket === "day" ? r.id === R.today : addDays(r.id, 6) >= R.today);
        return {
          r, id: r.id, share: total ? val(r.totals, k) / total : 0, change: changeOf(r.totals, r.previous, k),
          trend: r.trend ? cutTrend(r.trend).map((p) => p[k]) : null, picked: picked != null && picked === r.id, drill: drillable(r),
          today, partial: today || (isDay && hourNow != null && r.id === `${R.today}T${pad(hourNow)}`),
        };
      });
      const { key, dir } = sortSpec();
      const sgn = dir === "asc" ? 1 : -1;
      const v = (x) => {
        const t = x.r.totals;
        switch (key) {
          case "name": return isDay ? x.id : x.r.label.toLowerCase();
          case "cache": return t.input ? t.cache_read / t.input : -1;
          case "latency": return t.requests ? t.avg_latency_ms : -1;
          case "share": return x.share;
          case "change": return x.change ? (x.change.k === "pct" ? x.change.v : x.change.k === "new" ? Infinity : 0) : null;
          default: return t[key];
        }
      };
      items.sort((a, b) => {
        const va = v(a), vb = v(b);
        if (va == null || vb == null) return va == null && vb == null ? b.r.totals.usd - a.r.totals.usd : va == null ? 1 : -1;
        if (typeof va === "string") return sgn * va.localeCompare(vb) || b.r.totals.usd - a.r.totals.usd;
        return sgn * (va - vb) || b.r.totals.usd - a.r.totals.usd || a.r.label.localeCompare(b.r.label);
      });
      const barMax = Math.max(0, ...items.map((x) => val(x.r.totals, k)));
      return {
        g, k, items, barMax, lastPartial, isDay,
        total: (() => {
          // Day rows compare with the day before, so their total compares with the span before.
          // Other groups list every row used in either span, so their sums add up on both sides.
          const before = isDay ? (M.previous ? M.previous.totals : null) : havePrev ? prevSum : null;
          // A group ignores the filter on its own dimension, so with one
          // picked the table still sums all of them, not the picked one.
          const all = !isDay && picked != null;
          return { r: { label: all ? `All ${NOUN[g][1]}` : "Total", totals: sum, previous: before }, all, share: 1, change: changeOf(sum, before, k), trend: isDay ? null : cutTrend(trendSum).map((p) => p[k]) };
        })(),
        multiProvider: M.groups.provider.length > 1,
        // The account list ignores its own filter, so it can span providers the
        // filtered provider list doesn't: name the provider whenever it does.
        accountProviders: new Set((M.groups.account || []).map((r) => r.detail)).size > 1,
      };
    }
    function nameHTML(x, V) {
      const r = x.r;
      const none = r.id === "none" || /^Removed /.test(r.label);
      const mono = V.g === "model" ? " mono" : "";
      const mark = (V.g === "model" || V.g === "provider") && V.multiProvider && r.provider !== undefined ? icon(V.g === "provider" ? r.id : r.provider, "currentColor", 14) : "";
      const extra = x.today ? `<span class="muted">so far</span>` : V.g === "account" && r.detail && V.accountProviders ? `<span class="muted">${esc(r.detail)}</span>` : "";
      return `<div class="mt-name">${mark}<span class="mt-nm${mono}${none ? " none" : ""}" title="${esc(r.label)}">${esc(r.label)}</span>${extra}</div>`;
    }
    function cellsHTML(x, V, isTotal) {
      const t = x.r.totals;
      let trend;
      if (V.isDay) trend = isTotal ? `<td class="mt-trend"></td>` : `<td class="mt-trend"><div class="mt-dbar"><i style="width:${V.barMax ? (val(t, V.k) / V.barMax * 100).toFixed(2) : 0}%${val(t, V.k) > 0 ? ";min-width:2px" : ""}"></i></div></td>`;
      else trend = `<td class="mt-trend" data-tip="trend">${spark(x.trend || [], V.lastPartial)}</td>`;
      const errs = t.errors ? `<span title="${F.pct1(t.errors / t.requests)} of requests">${fmt.int(t.errors)}</span>` : `<span class="muted">0</span>`;
      const cache = t.input ? t.cache_read / t.input : 0;
      return trend +
        `<td class="r">${fmt.int(t.requests)}</td>` +
        `<td class="r" data-tip="tokens">${fmt.tokens(t.tokens)}</td>` +
        `<td class="r"><span class="mt-cell"><span class="bar"><i style="width:${(cache * 100).toFixed(2)}%"></i></span><span class="pct">${t.input ? F.pct1(cache) : "–"}</span></span></td>` +
        `<td class="r">${errs}</td>` +
        `<td class="r">${t.requests ? F.ms(t.avg_latency_ms) : `<span class="muted">–</span>`}</td>` +
        `<td class="r">${fmt.usd(t.usd)}</td>` +
        `<td class="r">${isTotal ? (x.all ? "" : `<span class="mt-cell mt-share"><span class="pct">100%</span></span>`) : `<span class="mt-cell mt-share"><span class="bar"><i style="width:${(x.share * 100).toFixed(2)}%"></i></span><span class="pct">${F.share(x.share)}</span></span>`}</td>` +
        `<td class="r" data-tip="change">${changeHTML(x.change)}</td>`;
    }
    function renderLedger(anim, live) {
      const V = (view = ledgerView());
      const { key, dir } = sortSpec();
      const nameLabel = V.isDay ? { hour: "Hour", week: "Week", day: "Day" }[M.bucket] : DIM[V.g];
      el.thead.innerHTML = COLS.map((c) => {
        if (!c.sort) return `<th scope="col" class="mt-trend"><span class="mt-th">${V.isDay ? FOCUS[V.k] : `${FOCUS[V.k]} by ${M.bucket}`}</span></th>`;
        const sorted = c.sort === key;
        const label = c.id === "name" ? nameLabel : c.short ? `<span class="mt-long">${c.label}</span><span class="mt-short">${c.short}</span>` : c.label;
        const ind = `<span class="ind" aria-hidden="true">${sorted ? (dir === "asc" ? "↑" : "↓") : ""}</span>`;
        return `<th scope="col" class="${c.id === "name" ? "" : "r"}"${sorted ? ` aria-sort="${dir === "asc" ? "ascending" : "descending"}"` : ""}><button type="button" class="mt-sort" data-sort="${c.sort}"${c.title ? ` title="${esc(c.title)}"` : ""}>${c.id === "name" ? `<span class="lbl">${label}</span>${ind}` : `${ind}<span class="lbl">${label}</span>`}</button></th>`;
      }).join("");
      renderCrumbs();
      el.caption.textContent = `Usage by ${DIM[V.g].toLowerCase()}${S.filters.length ? " for " + S.filters.map(filterLabel).join(", ") : ""}, ${el.meta.textContent}`;
      const had = focusedRow();
      if (!M.totals.requests) {
        const last = S.filters[S.filters.length - 1];
        const scope = last ? ` for ${filterLabel(last)}` : "";
        el.body.innerHTML = `<tr><td class="mt-empty" colspan="${COLS.length}"><div class="mt-empty-in"><span class="strong">No usage${esc(scope)} in this range</span><span class="subtle">${S.filters.length ? "Pick a longer range, or go back to all usage" : "Pick a longer range"}</span>${S.filters.length ? `<button type="button" class="btn btn-secondary btn-sm" data-all>Back to all usage</button>` : ""}</div></td></tr>`;
        el.foot.innerHTML = "";
        rows = [];
        return;
      }
      rows = V.items;
      if (!rows.some((x) => x.id === U.active)) U.active = rows.length ? rows[0].id : null;
      el.body.innerHTML = rows.map((x) => {
        const cls = [x.drill ? "drill" : "", x.r.totals.requests ? "" : "zero", x.picked ? "picked" : ""].filter(Boolean).join(" ");
        return `<tr data-id="${esc(x.id)}" class="${cls}" tabindex="${x.id === U.active ? 0 : -1}"${x.picked ? ' aria-current="true"' : ""}><td>${nameHTML(x, V)}</td>${cellsHTML(x, V, false)}</tr>`;
      }).join("");
      const n = rows.filter((x) => x.r.totals.requests > 0).length;
      const count = V.total.all ? "" : `<span class="muted">${V.isDay ? fmt.plural(n, M.bucket, M.bucket + "s") : fmt.plural(n, NOUN[V.g][0], NOUN[V.g][1])}</span>`;
      el.foot.innerHTML = `<tr><td><div class="mt-name"><span>${esc(V.total.r.label)}</span>${count}</div></td>${cellsHTML(V.total, V, true)}</tr>`;
      if (had) focusRow(had, true);
      if (anim && !live) [el.body, el.foot].forEach((n2) => n2.animate([{ opacity: 0.25 }, { opacity: 1 }], { duration: 150, easing: EASE }));
    }
    function renderCrumbs() {
      const fl = S.filters, parts = [];
      parts.push(fl.length ? `<button type="button" class="mt-crumb" data-crumb="0">All usage</button>` : `<span class="mt-crumb-here">All usage</span>`);
      fl.forEach((f, i) => {
        const label = esc(filterLabel(f)), mono = f.dim === "model" ? " mono" : "";
        parts.push(`<span class="mt-sep" aria-hidden="true">/</span>`);
        parts.push(i < fl.length - 1 ? `<button type="button" class="mt-crumb${mono}" data-crumb="${i + 1}" title="${label}">${label}</button>` : `<span class="mt-crumb-here${mono}" title="${label}">${label}</span>`);
      });
      parts.push(`<span class="mt-sep" aria-hidden="true">/</span><span class="mt-crumb-dim" aria-current="location">${DIM[S.group]}</span>`);
      el.crumbs.innerHTML = parts.join("");
    }

    // ----- ledger: navigation -----
    function addFilter(dim, id, group) {
      const filters = S.filters.filter((f) => f.dim !== dim).concat({ dim, id });
      commit({ ...S, filters, group: group || S.group, sort: S.sort && S.sort !== "name" ? S.sort : null }, { push: true, anim: "morph" });
    }
    function drill(id, keyboard) {
      const x = rows.find((r) => r.id === id);
      if (!x || !x.drill) return;
      U.active = null;
      U.focusAfter = !!keyboard;
      if (S.group === "day") {
        const from = M.bucket === "week" ? (id < M.from ? M.from : id) : id.slice(0, 10);
        const end = M.bucket === "week" ? addDays(id, 6) : from;
        const to = end > M.to ? M.to : end;
        commit({ ...S, from, to, group: nextAfter(S.filters, "day"), sort: null }, { push: true, anim: "fade" });
      } else {
        const filters = S.filters.filter((f) => f.dim !== S.group).concat({ dim: S.group, id });
        commit({ ...S, filters, group: nextAfter(filters, S.group), sort: S.sort === "name" ? null : S.sort }, { push: true, anim: "fade" });
      }
    }
    function crumb(i) {
      const f = S.filters[i];
      if (!f) return;
      U.active = f.id;
      commit({ ...S, filters: S.filters.slice(0, i), group: f.dim }, { push: true, anim: "fade" });
    }
    function back() { if (depth() > 0) history.back(); }
    const focusedRow = () => (document.activeElement && el.body && el.body.contains(document.activeElement) ? document.activeElement.dataset.id : null);
    function focusRow(id, quiet) {
      const trs = [...el.body.querySelectorAll("tr[data-id]")];
      if (!trs.length) return;
      const tr = trs.find((r) => r.dataset.id === id) || trs[0];
      trs.forEach((r) => (r.tabIndex = r === tr ? 0 : -1));
      U.active = tr.dataset.id;
      tr.focus({ preventScroll: quiet });
    }

    // ----- ledger: tooltips -----
    function onTableMove(e) {
      if (e.pointerType && e.pointerType !== "mouse") return;
      const cell = e.target.closest("[data-tip]"), tr = cell && cell.closest("tr");
      const x = tr && (tr.dataset.id != null ? rows.find((r) => r.id === tr.dataset.id) : tr.closest("tfoot") ? view.total : null);
      if (!cell || !x) { if (U.tipFor && U.tipFor !== "chart") hideTip(); return; }
      const kind = cell.dataset.tip, k = view.k;
      if (kind === "trend") {
        const s = cell.querySelector("svg"), values = x.trend;
        if (!s || !values || !values.length) return hideTip();
        const r = s.getBoundingClientRect(), n = values.length;
        const i = n > 1 ? clamp(Math.round(((e.clientX - r.left - 2) / (r.width - 4)) * (n - 1)), 0, n - 1) : 0;
        const max = Math.max(...values, 0);
        const cx = n > 1 ? 2 + i * (92 / (n - 1)) : 94, cy = max ? 18 - (values[i] / max) * 16 : 18;
        const h = s.querySelector(".h");
        h.setAttribute("cx", cx.toFixed(1));
        h.setAttribute("cy", cy.toFixed(1));
        if (U.scrub && U.scrub !== s) U.scrub.classList.remove("scrub");
        s.classList.add("scrub");
        U.scrub = s;
        const b = M.series[i], when = M.bucket === "hour" ? `${b.label} to ${pad((+b.start.slice(11) + 1) % 24)}:00` : M.bucket === "week" ? `Week of ${F.day(b.start)}` : F.dayLong(b.start);
        const soFar = (M.bucket === "hour" && i === n - 1 && view.lastPartial) || (M.bucket !== "hour" && b.start <= M.today && i === M.series.length - 1 && M.to >= M.today);
        el.tip.innerHTML = `<div class="mt-tip-h">${when}${soFar ? ` <span class="muted">so far</span>` : ""}</div><div class="mt-tip-r"><span>${FOCUS[k]}</span><b>${F.metric(k, values[i])}</b></div>`;
        U.tipFor = cell;
        const a = cell.getBoundingClientRect(), px = r.left + (cx / 96) * r.width;
        el.tip.hidden = false;
        const tw = el.tip.offsetWidth, th = el.tip.offsetHeight;
        let top = a.top - th - 6;
        if (top < 8) top = a.bottom + 6;
        el.tip.style.transform = `translate(${Math.round(clamp(px - tw / 2, 8, innerWidth - tw - 8))}px, ${Math.round(clamp(top, 8, innerHeight - th - 8))}px)`;
        return;
      }
      if (U.tipFor === cell) return;
      if (U.scrub) { U.scrub.classList.remove("scrub"); U.scrub = null; }
      const t = x.r.totals;
      if (kind === "tokens") {
        el.tip.innerHTML = `<div class="mt-tip-h">${fmt.int(t.tokens)} tokens</div>` + [["Uncached input", t.uncached], ["Cache read", t.cache_read], ["Cache write", t.cache_write], ["Output", t.output]].map(([l, n]) => `<div class="mt-tip-r"><span>${l}</span><b>${fmt.tokens(n)}</b></div>`).join("");
      } else if (kind === "change") {
        const p = x.r.previous;
        if (!p) el.tip.innerHTML = `<div>${M.previous ? "No earlier figure to compare" : "No earlier span on record to compare"}</div>`;
        else el.tip.innerHTML = `<div class="mt-tip-h">${FOCUS[k]} ${changeWords(x)}</div><div class="mt-tip-r"><span>Before</span><b>${F.metric(k, val(p, k))}</b></div><div class="mt-tip-r"><span>Now</span><b>${F.metric(k, val(t, k))}</b></div>`;
      } else return;
      U.tipFor = cell;
      const a = cell.getBoundingClientRect();
      el.tip.hidden = false;
      const tw = el.tip.offsetWidth, th = el.tip.offsetHeight;
      let top = a.top - th - 6;
      if (top < 8) top = a.bottom + 6;
      el.tip.style.transform = `translate(${Math.round(clamp(a.left + a.width / 2 - tw / 2, 8, innerWidth - tw - 8))}px, ${Math.round(clamp(top, 8, innerHeight - th - 8))}px)`;
    }

    // What a row's change compares with. A running span, day or hour
    // compares with the one before up to the same time.
    function changeWords(x) {
      const running = M.from <= M.today && M.to >= M.today;
      if (view.g !== "day" || x === view.total) {
        if (!M.previous) return `vs the ${M.bucket} before`;
        if (M.from === M.today && M.to === M.today) return "vs yesterday at this time";
        return `vs ${spanWords(M.previous.from, M.previous.to)}${running ? ", up to this time of day" : ""}`;
      }
      if (!x.partial) return `vs the ${M.bucket} before`;
      return { hour: "vs the same minutes of the hour before", day: "vs yesterday at this time", week: "vs last week at this time" }[M.bucket];
    }

    // ----- CSV of the table on screen -----
    function csv() {
      if (!view || !M.totals.requests) return;
      // A spreadsheet runs a cell that starts with = + - @ (or a tab or CR
      // before one) as a formula, so text like that gets a leading quote.
      // Numbers are left as they are: "-0.25" is a number, not a formula.
      const q = (v) => {
        let s = String(v);
        if (/^[=+\-@\t\r]/.test(s) && !/^-?\d+(\.\d+)?$/.test(s)) s = "'" + s;
        return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
      };
      const head = [DIM[view.g], "ID", "Requests", "Tokens", "Uncached input", "Cache read", "Cache write", "Output", "Cache read share", "Failed", "Avg latency ms", "API-equivalent cost USD", "Share", "Change"];
      const line = (x) => {
        const t = x.r.totals;
        return [x.r.label, x.id ?? "", t.requests, t.tokens, t.uncached, t.cache_read, t.cache_write, t.output, t.input ? (t.cache_read / t.input).toFixed(4) : "", t.errors, Math.round(t.avg_latency_ms), t.usd.toFixed(4), x.all ? "" : x.share.toFixed(4), x.change && x.change.k === "pct" ? x.change.v.toFixed(4) : ""].map(q).join(",");
      };
      const lines = [head.map(q).join(",")].concat(rows.map(line), line(view.total));
      saveFile(new Blob([lines.join("\n") + "\n"], { type: "text/csv" }), `meter-by-${view.g}-${M.from}-to-${M.to}.csv`);
    }

    // ----- the calendar image to share -----
    // A picture of the days in a span, drawn on the canvas the dialog previews,
    // so what's copied or downloaded is what's on screen. It counts the whole
    // instance, never the page's filters, and names no account, key or address.
    const Picture = (() => {
      const W = 1200, H = 675, SCALE = 2, PAD = 64, TOP_Y = 116; // 16:9, the shape social feeds show uncropped
      const SPANS = { "30d": 30, "90d": 90, year: 365 };
      const css = (name) => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
      const mix = (a, b, t) => "#" + [1, 3, 5].map((i) => {
        const x = parseInt(a.slice(i, i + 2), 16), y = parseInt(b.slice(i, i + 2), 16);
        return Math.round(x + (y - x) * t).toString(16).padStart(2, "0");
      }).join("");

      let ready = null;
      // Always Inter: SF Pro is licensed for interfaces, not for pictures people post.
      const assets = () => (ready ||= Promise.all([
        new Promise((resolve, reject) => { const i = new Image(); i.onload = () => resolve(i); i.onerror = () => reject(new Error("Couldn't load the logo")); i.src = "/assets/mark.svg"; }),
        ...["400 24px Inter", "500 24px Inter", "600 96px Inter", '400 20px "Geist Mono"'].map((f) => document.fonts.load(f)),
      ]).then(([mark]) => mark).catch((e) => { ready = null; throw e; }));

      async function load(span, today) {
        const from = addDays(today, 1 - SPANS[span]);
        const [data, mark] = await Promise.all([get(`from=${from}&to=${today}&bucket=day`), assets()]);
        return { data, mark, span };
      }

      // What the picture says, worked out from the response alone.
      function summary({ data, span }, { metric, cost, models }) {
        const days = data.series.map((b) => ({ day: b.start, v: val(b.totals, metric), used: b.totals.requests > 0, before: b.start < data.first_day }));
        let streak = 0, run = 0;
        for (const d of days) { run = d.used ? run + 1 : 0; streak = Math.max(streak, run); }
        const busiest = days.reduce((a, b) => (b.v > a.v ? b : a));
        const active = days.filter((d) => d.used).length;
        // The shade tops out at the 95th percentile, so one spike doesn't darken every other day.
        const used = days.map((d) => d.v).filter((v) => v > 0).sort((a, b) => a - b);
        const full = used[Math.floor((used.length - 1) * 0.95)] || 1;
        const t = data.totals;
        const money = (v) => (v >= 100 ? "$" + fmt.int(Math.round(v)) : fmt.usd(v));
        const figure = {
          tokens: { k: "Tokens", v: fmt.tokens(t.tokens), unit: "tokens" },
          requests: { k: "Requests", v: fmt.int(t.requests), unit: "requests" },
          usd: { k: "API-equivalent cost", v: money(t.usd), unit: "at API list prices" },
        };
        const others = ["tokens", "requests", "usd"].filter((m) => m !== metric && (m !== "usd" || cost)).map((m) => figure[m]);
        const stats = [
          ...others,
          { k: "Longest streak", v: fmt.plural(streak, "day", "days") },
          { k: "Busiest day", v: F.day(busiest.day) },
          { k: "Active days", v: `${active} of ${days.filter((d) => !d.before).length}` },
        ].slice(0, 4);
        const ranked = data.groups.model.map((r) => ({ name: r.id, v: val(r.totals, metric) })).filter((r) => r.v > 0).sort((a, b) => b.v - a.v);
        const total = ranked.reduce((a, r) => a + r.v, 0);
        const from = data.from < data.first_day ? data.first_day : data.from;
        return {
          span, days, full, stats, hero: figure[metric],
          dates: from === data.to ? F.day(from) : `${F.day(from)} to ${F.day(data.to)} ${data.to.slice(0, 4)}`,
          models: models ? ranked.map((r) => ({ name: r.name, share: r.v / total })) : [],
        };
      }

      function draw(canvas, loaded, opts) {
        const s = summary(loaded, opts);
        canvas.width = W * SCALE; canvas.height = H * SCALE;
        const c = canvas.getContext("2d");
        c.scale(SCALE, SCALE);
        const strong = css("--color-text-strong"), subtle = css("--color-text-subtle"), ink = css("--color-ink");
        const font = (size, weight = 400, mono) => { c.font = `${weight} ${size}px ${mono ? '"Geist Mono"' : "Inter"}, sans-serif`; };
        const text = (str, x, y, size, color, { weight, mono, align = "left" } = {}) => {
          font(size, weight, mono);
          c.fillStyle = color; c.textAlign = align; c.textBaseline = "alphabetic";
          c.fillText(str, x, y);
          return c.measureText(str).width;
        };
        const box = (x, y, w, h, r, color) => { c.fillStyle = color; c.beginPath(); c.roundRect(x, y, w, h, r); c.fill(); };

        c.fillStyle = css("--color-page");
        c.fillRect(0, 0, W, H);
        c.drawImage(loaded.mark, PAD, 50, 32, 32);
        text("Mainspring", PAD + 44, 74, 24, strong, { weight: 500 });
        text(s.dates, W - PAD, 74, 24, subtle, { align: "right" });

        const bottom = s.models.length ? drawModels() : H - PAD;
        const wide = s.span === "year";
        const lead = (parseDay(s.days[0].day).getUTCDay() + 6) % 7; // weekdays before the first day in its week
        const weeks = Math.ceil((lead + s.days.length) / 7);
        const month = s.span === "30d"; // weeks as rows, like a wall calendar; the longer spans have weeks as columns
        const pitch = wide ? (W - 2 * PAD) / (weeks - 0.15) : month ? 56 : 46;
        const gridW = (month ? 7 : weeks) * pitch, gridH = (month ? weeks : 7) * pitch;
        const LABELS = 32, STAT = 64;

        if (wide) {
          const free = bottom - TOP_Y - (96 + LABELS + gridH + STAT), gap = free / 4;
          let y = TOP_Y + gap;
          const w = drawHero(PAD, y + 80, 700);
          text(s.hero.unit, PAD + w + 18, y + 80, 32, subtle);
          y += 96 + gap;
          drawDays(PAD, y + LABELS);
          y += LABELS + gridH + gap;
          s.stats.forEach((x, i) => drawStat(x, PAD + i * (W - 2 * PAD) / 4, y));
        } else {
          const y = TOP_Y + (bottom - TOP_Y - LABELS - gridH) / 2;
          const gx = W - PAD - gridW + pitch * 0.15, left = gx - PAD - 48;
          drawDays(gx, y + LABELS);
          const top = y + (LABELS + gridH - 336) / 2;
          drawHero(PAD, top + 76, left);
          text(s.hero.unit, PAD, top + 128, 32, subtle);
          s.stats.forEach((x, i) => drawStat(x, PAD + (i % 2) * Math.min(left / 2, 240), top + 176 + (i >> 1) * 96));
        }

        // Shrinks a long figure to its column.
        function drawHero(x, y, max) {
          let size = 104;
          font(size, 600);
          size = Math.min(size, Math.floor(size * max / c.measureText(s.hero.v).width));
          return text(s.hero.v, x, y, size, ink, { weight: 600 });
        }
        function drawStat({ k, v }, x, y) {
          text(k, x, y + 20, 20, subtle);
          text(v, x, y + 56, 30, strong, { weight: 500 });
        }
        function drawDays(x0, y0) {
          const size = pitch * 0.85, r = Math.max(3, size * 0.18);
          const low = css("--color-series-5"), empty = css("--color-surface-hover");
          if (month) WEEKDAYS.forEach((d, i) => text(d, x0 + i * pitch + size / 2, y0 - 14, 18, subtle, { align: "center" }));
          let labelEnd = -Infinity;
          s.days.forEach((d, i) => {
            const cell = lead + i, week = Math.floor(cell / 7), wd = cell % 7;
            const x = x0 + (month ? wd : week) * pitch, y = y0 + (month ? week : wd) * pitch;
            const t = Math.min(1, d.v / s.full);
            if (d.before) {
              c.strokeStyle = empty; c.lineWidth = 1;
              c.beginPath(); c.roundRect(x + 0.5, y + 0.5, size - 1, size - 1, r); c.stroke();
            } else box(x, y, size, size, r, d.v > 0 ? mix(low, ink, t) : empty);
            const date = +d.day.slice(8);
            if (month) text(String(date), x + size / 2, y + size / 2 + 6, 18, d.v > 0 && t > 0.25 ? css("--color-on-ink") : d.before ? css("--color-text-muted") : strong, { align: "center" });
            // A month is named over the first column that starts in it, when there's room.
            else if ((i === 0 || date === 1) && x >= labelEnd) {
              const next = i === 0 && s.days.findIndex((e, j) => j > 0 && e.day.endsWith("-01"));
              if (i === 0 && next > 0 && (Math.floor((lead + next) / 7) - week) * pitch < 44) return;
              labelEnd = x + text(F.month(d.day), x, y0 - 14, 18, subtle) + 8;
            }
          });
        }
        // The top models as one bar and its legend. Returns where the space above it ends.
        function drawModels() {
          const tones = [4, 2, 3, 1, 5].map((n) => css(`--color-series-${n}`)), SIZE = 20, GAP = 32, SW = 22;
          const width = (e) => { font(SIZE, 400, e.mono); const n = c.measureText(e.name).width; font(SIZE); return SW + n + 10 + c.measureText(F.share(e.share)).width; };
          const short = (n) => (n.length > 28 ? n.slice(0, 27) + "…" : n);
          let list;
          for (let n = Math.min(4, s.models.length); n >= 1; n--) {
            list = s.models.slice(0, n).map((m) => ({ ...m, name: short(m.name), mono: true }));
            const rest = s.models.slice(n).reduce((a, m) => a + m.share, 0);
            if (rest > 0) list.push({ name: "Other", share: rest });
            if (list.reduce((a, e) => a + width(e) + GAP, -GAP) <= W - 2 * PAD) break;
          }
          const barY = H - PAD - 44, room = W - 2 * PAD - 3 * (list.length - 1);
          let x = PAD, lx = PAD;
          list.forEach((e, i) => {
            const w = room * e.share;
            box(x, barY, w, 10, Math.min(3, w / 2), tones[i]);
            x += w + 3;
            box(lx, H - PAD - 13, 12, 12, 3, tones[i]);
            const n = text(e.name, lx + SW, H - PAD, SIZE, strong, { mono: e.mono });
            text(F.share(e.share), lx + SW + n + 10, H - PAD, SIZE, subtle);
            lx += width(e) + GAP;
          });
          return barY;
        }
        return `${s.hero.v} ${s.hero.unit}, ${s.dates}. ${s.stats.map((x) => `${x.k}: ${x.v}`).join(". ")}`;
      }

      return { load, draw };
    })();
    function share() {
      if (!M) return;
      const days = daysIn(M.first_day, M.today);
      const span = S.range === "all" ? (days > 90 ? "year" : "90d") : S.range === "90d" ? "90d" : "30d";
      app.openShare({ span, metric: S.metric, today: M.today });
    }

    // ----- events -----
    function wire() {
      wireChart();
      on(root, "click", (e) => {
        const t = e.target.closest("[data-range],[data-clear-span],[data-metric],[data-group],[data-chip],[data-sort],[data-crumb],[data-retry],[data-all],[data-r='back'],[data-r='csv'],[data-r='share'],tbody tr[data-id]");
        if (!t) return;
        const d = t.dataset;
        if (d.range) {
          if (d.range === S.range && !S.from) return;
          U.focus = U.anchor = -1;
          hideHover();
          commit({ ...S, range: d.range, from: null, to: null }, { anim: "fade" });
        } else if (t.hasAttribute("data-clear-span")) clearSpan();
        else if (d.metric) { if (d.metric !== S.metric) commit({ ...S, metric: d.metric }, { anim: "morph" }); }
        else if (d.group) { if (d.group !== S.group) { U.active = null; commit({ ...S, group: d.group, sort: S.sort === "name" ? null : S.sort }, { anim: "fade" }); } }
        else if (d.chip) {
          commit({ ...S, filters: S.filters.filter((f) => f.dim !== d.chip) }, { push: true, anim: "morph" });
          (el.chips.querySelector(".mt-chip") || el.range.querySelector('[aria-pressed="true"]'))?.focus();
        } else if (d.sort) {
          const cur = sortSpec();
          const dir = cur.key === d.sort ? (cur.dir === "desc" ? "asc" : "desc") : d.sort === "name" && S.group !== "day" ? "asc" : "desc";
          hideTip();
          commit({ ...S, sort: d.sort, dir }); // an instant reorder, no animation
        } else if (d.crumb != null) crumb(+d.crumb);
        else if (t.hasAttribute("data-retry")) load();
        else if (t.hasAttribute("data-all")) commit({ ...S, filters: [] }, { push: true, anim: "fade" });
        else if (d.r === "back") back();
        else if (d.r === "csv") csv();
        else if (d.r === "share") share();
        else if (d.id != null) drill(d.id, e.detail === 0);
      });
      on(el.body, "keydown", (e) => {
        const tr = e.target.closest("tr[data-id]");
        if (!tr || e.metaKey || e.ctrlKey || e.altKey) return;
        const trs = [...el.body.querySelectorAll("tr[data-id]")], i = trs.indexOf(tr);
        const to = (j) => { e.preventDefault(); focusRow(trs[clamp(j, 0, trs.length - 1)].dataset.id); };
        if (e.key === "ArrowDown") to(i + 1);
        else if (e.key === "ArrowUp") to(i - 1);
        else if (e.key === "Home") to(0);
        else if (e.key === "End") to(trs.length - 1);
        else if (e.key === "Enter") { e.preventDefault(); drill(tr.dataset.id, true); }
      });
      on(el.body, "focusin", (e) => {
        const tr = e.target.closest && e.target.closest("tr[data-id]");
        if (!tr) return;
        el.body.querySelectorAll("tr[data-id]").forEach((r) => (r.tabIndex = r === tr ? 0 : -1));
        U.active = tr.dataset.id;
      });
      const table = root.querySelector(".mt-t");
      on(table, "pointermove", onTableMove);
      on(table, "pointerleave", () => { if (U.tipFor && U.tipFor !== "chart") hideTip(); });
      on(document, "keydown", (e) => {
        if (/^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName) || e.target.isContentEditable || (app && (app.dialog || app.drawer))) return;
        if (e.key === "Backspace" && !e.metaKey && !e.ctrlKey && !e.altKey && depth() > 0) { e.preventDefault(); back(); }
        else if (e.key === "Escape" && S.from && e.target !== el.plot) clearSpan();
      });
      on(window, "scroll", () => {
        if (U.drag) return;
        if (document.activeElement === el.plot && el.plot.matches(":focus-visible") && U.focus >= 0) showAt(U.focus);
        else if (U.tipFor) { hideTip(); hideHover(); }
      }, { passive: true });
      let lastW = el.plot.clientWidth;
      const ro = new ResizeObserver(() => {
        const w = el.plot.clientWidth;
        if (w && w !== lastW && M) { lastW = w; draw(); hideTip(); }
      });
      ro.observe(el.plot);
      cleanups.push(() => ro.disconnect());
    }

    return {
      mount, unmount, Picture,
      // Called by the router (and Back) and by live updates.
      load(opts = {}) {
        if (opts.live) return load({ live: true });
        // Same data as on screen (Back to an earlier grouping, or returning to
        // the page): draw it now, then check it's still current.
        const next = parse();
        const same = S && M && mainQuery(next) === mainQuery(S) && baseQuery(next) === baseQuery(S);
        S = next;
        if (same) render("fade");
        return load({ anim: same ? undefined : M ? "fade" : undefined });
      },
    };
  })();

  window.Mainspring = { fmt, icon, MARK, SPINNER, api, T, PROVIDERS, Shot };

  document.addEventListener("alpine:init", () => {
    Alpine.data("app", () => ({
      fmt, icon, MARK, SPINNER, PROVIDERS, ROUTES, noun, api, T,
      now: Date.now(),
      route: "pool",
      auth: null,          // /api/auth/state
      authError: "",
      authBusy: false,
      setup: { code: "", verified: false, name: "", step: 1, error: "", backupName: "" },
      endpoint: location.origin + "/v1",
      pool: null, poolError: "",
      sessions: null, sessionsError: "",
      usage30: null, // the last 30 days from /api/meter, for the Sources page
      logTab: "failed", failures: null, failuresError: "", logLines: [], logSeq: 0, logLoaded: false, logError: "", logFilter: "all", logTrace: "off",
      keys: null, keysError: "",
      models: null, modelsError: "", modelSearch: "", modelSource: "",
      settings: null, settingsError: "", authKeys: [],
      drawer: null, drawerData: null,
      dialog: null,        // { kind, ...state }
      checking: {},
      resetRetry: null, // { key, id } of a reset spend the provider didn't refuse but that didn't finish
      resetting: {}, // account id -> a spend is under way
      timers: [],
      // Live updates: /api/events names what changed and the panel reloads that.
      es: null, live: false, lastEvent: 0, lastSafety: 0, dirty: {},
      updates: null, changelog: null, unseen: false,
      tailnet: null, tn: { name: "mainspring", authKey: "", showKey: false, busy: false, error: "" },
      shot: localStorage.getItem("ms.screenshot") === "1",

      async init() {
        // Installable as an app; the worker only shows a page when Mainspring is unreachable.
        if ("serviceWorker" in navigator && window.isSecureContext) navigator.serviceWorker.register("/sw.js").catch(() => {});
        window.addEventListener("hashchange", () => this.go());
        window.addEventListener("ms:signed-out", () => { this.stopLive(); this.loadAuth(); });
        document.addEventListener("visibilitychange", () => { if (!document.hidden) { this.startLive(); this.flush(); } });
        setInterval(() => { this.now = Date.now(); }, 1000);
        Shot.known = () => this.privateValues();
        if (this.shot) Shot.enable();
        await this.loadAuth();
        const setupCode = new URLSearchParams(location.search).get("setup");
        if (setupCode) {
          history.replaceState(null, "", location.pathname + location.hash);
          if (this.auth && this.auth.setupNeeded) { this.setup.code = setupCode; await this.verifySetup(); }
        }
        this.go();
        setInterval(() => this.poll(), 10000);
        document.addEventListener("keydown", (e) => {
          if (e.key === "Escape") { if (this.dialog) this.closeDialog(); else if (this.drawer) this.closeDrawer(); }
        });
      },
      async loadAuth() {
        try { this.auth = await api("GET", "/api/auth/state"); this.authError = ""; }
        catch (e) { this.authError = e.message; }
      },
      get signedIn() { return this.auth && this.auth.signedIn; },
      go() {
        // "#/meter?range=30d&…": the part after ? is the page's own state.
        const h = location.hash.replace(/^#\/?/, "").split("?")[0] || "pool";
        const was = this.route;
        this.route = ROUTES.includes(h) ? h : "pool";
        if (was === "meter" && this.route !== "meter") Meter.unmount();
        this.closeDrawer();
        this.dirty = {};
        if (this.signedIn) { this.startLive(); this.load(this.route); if (!this.updates) this.loadUpdates(); this.seedTimezone(); }
      },
      load(r, live) {
        const map = { pool: this.loadPool, sessions: this.loadSessions, keys: this.loadKeys, meter: this.loadMeter, sources: this.loadSources, log: this.loadLogPage, settings: this.loadSettings };
        (map[r] || (() => {})).call(this, live);
        if (r !== "pool" && !this.pool) this.loadPool();
      },
      // With a live stream, polling only catches what changes with time alone
      // (sessions ageing out, cooldowns ending), once a minute. Without one, or
      // when the stream has gone quiet, it polls every 10 s as before.
      poll() {
        if (!this.signedIn || document.hidden || this.dialog) return;
        const now = Date.now();
        if (this.live && now - this.lastEvent < 45000) {
          if (now - this.lastSafety < 60000) return;
        } else if (this.es && this.live) {
          this.stopLive(); this.startLive();
        }
        this.lastSafety = now;
        if (this.route === "pool") this.loadPool();
        if (this.route === "sessions") this.loadSessions();
        if (this.drawer) this.openDrawer(this.drawer, true);
      },

      startLive() {
        if (this.es || !this.signedIn || !window.EventSource) return;
        const es = new EventSource("/api/events");
        let opened = false;
        this.es = es;
        const alive = () => { this.live = true; this.lastEvent = Date.now(); };
        es.addEventListener("hello", () => {
          alive();
          // After a reconnect, catch up on whatever changed while disconnected.
          if (opened) this.changed(["pool", "sessions", "meter", "keys", "settings"]);
          opened = true;
        });
        es.addEventListener("ping", alive);
        es.addEventListener("change", (e) => {
          alive();
          let topics = [];
          try { topics = JSON.parse(e.data).topics || []; } catch { /* ignore */ }
          this.changed(topics);
        });
        es.onerror = () => {
          this.live = false;
          // A closed stream (signed out, server gone) isn't retried by the
          // browser; check the sign-in and try again later.
          if (es.readyState === EventSource.CLOSED && this.es === es) {
            this.es = null;
            setTimeout(async () => { await this.loadAuth(); this.startLive(); }, 15000);
          }
        };
      },
      stopLive() {
        if (this.es) this.es.close();
        this.es = null; this.live = false;
      },
      changed(topics) {
        for (const t of topics) this.dirty[t] = true;
        this.flush();
      },
      // Reload what's on screen if it changed. Waits while the tab is hidden or
      // a dialog is open, so nothing shifts under a form.
      flush() {
        if (this.dirty.tailnet && this.signedIn) { delete this.dirty.tailnet; this.loadTailnet(); }
        if (!this.signedIn || document.hidden || this.dialog) return;
        const d = this.dirty;
        this.dirty = {};
        if (d.pool) this.loadPool();
        const need = { sessions: "sessions", keys: "keys", meter: "meter", settings: "settings", sources: "pool" }[this.route];
        if (need && d[need]) this.load(this.route, true);
        if (this.drawer && (d.pool || d.sessions)) this.openDrawer(this.drawer, true);
        if (d.updates) this.loadUpdates();
        if (this.route === "log") {
          if (d.pool && !this.pool) this.loadPool();
          if (d.meter) this.loadFailures();
          if (d.log) this.loadServerLog();
        }
      },

      // ----- log -----
      loadLogPage() { this.loadFailures(); this.loadServerLog(); },
      async loadFailures() {
        try { this.failures = (await api("GET", "/api/errors")).errors || []; this.failuresError = ""; }
        catch (e) { this.failuresError = e.message; }
      },
      // Fetches only lines newer than the last one shown, and keeps the view
      // pinned to the bottom when it already was.
      async loadServerLog() {
        let res;
        try { res = await api("GET", "/api/log?after=" + this.logSeq); this.logError = ""; }
        catch (e) { this.logError = e.message; return; }
        this.logTrace = res.trace || "off";
        const box = document.querySelector(".log-lines");
        const pinned = !box || box.scrollHeight - box.scrollTop - box.clientHeight < 24;
        if (res.entries.length) {
          this.logLines = this.logLines.concat(res.entries).slice(-1000);
          this.logSeq = res.entries[res.entries.length - 1].seq;
        }
        this.logLoaded = true;
        if (pinned) this.$nextTick(() => { const b = document.querySelector(".log-lines"); if (b) b.scrollTop = b.scrollHeight; });
      },
      // Failures grouped by day, newest first.
      failureDays() {
        const out = [];
        const today = new Date(this.now).toDateString();
        const yesterday = new Date(this.now - 864e5).toDateString();
        for (const f of this.failures || []) {
          const d = new Date(f.ts).toDateString();
          let g = out[out.length - 1];
          if (!g || g.key !== d) {
            g = { key: d, label: d === today ? "Today" : d === yesterday ? "Yesterday" : fmt.day(f.ts), items: [] };
            out.push(g);
          }
          g.items.push(f);
        }
        return out;
      },
      failureMeta(f) {
        const parts = [this.esc(f.provider_name || f.provider)];
        if (f.account) parts.push(this.esc(f.account));
        if (f.model) parts.push(`<span class="mono">${this.esc(f.model)}</span>`);
        if (f.key) parts.push("key " + this.esc(f.key));
        if (!f.status && f.latency_ms) parts.push("after " + Math.max(1, Math.round(f.latency_ms / 1000)) + " s");
        return parts.join(" · ");
      },
      // A trace's detail lines start with two spaces and belong to the line above.
      logRows() {
        const rows = [];
        let keep = false;
        for (const e of this.logLines) {
          const detail = e.line.startsWith("  ");
          const text = e.line.replace(/^mainspring /, "");
          if (!detail) keep = e.level === "error" || text.startsWith("trace ");
          if (this.logFilter === "errors" && !keep) continue;
          rows.push({ seq: e.seq, time: detail ? "" : this.logTime(e.ts), text, kind: detail ? "detail" : e.level });
        }
        return rows;
      },
      logTime(ms) { const d = new Date(ms); return [d.getHours(), d.getMinutes(), d.getSeconds()].map((n) => String(n).padStart(2, "0")).join(":"); },
      logText() { return this.logLines.map((e) => new Date(e.ts).toISOString() + " " + e.line).join("\n") + "\n"; },
      downloadLog() {
        const url = URL.createObjectURL(new Blob([this.logText()], { type: "text/plain" }));
        const a = document.createElement("a");
        const d = new Date();
        a.href = url;
        a.download = `mainspring-log-${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, "0")}${String(d.getDate()).padStart(2, "0")}-${String(d.getHours()).padStart(2, "0")}${String(d.getMinutes()).padStart(2, "0")}.txt`;
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      },

      // ----- tailnet -----
      async loadTailnet() {
        try { this.tailnet = await api("GET", "/api/tailnet"); }
        catch (e) { this.tailnet = { state: e.status === 404 ? "unavailable" : "error", error: e.message, peers: [] }; }
      },
      // The diagram shows real devices once joined; before that, kinds of device.
      tailnetPeers() {
        const peers = (this.tailnet && this.tailnet.peers) || [];
        if (!peers.length) return [{ name: "Laptop", icon: "laptop", generic: true }, { name: "Phone", icon: "phone", generic: true }, { name: "Server", icon: "server", generic: true }];
        return peers.map((p) => ({ name: p.name, online: p.online, icon: /ios|android/i.test(p.os) ? "phone" : /mac|windows/i.test(p.os) ? "laptop" : "server" }));
      },
      get tailnetBusy() { const s = this.tailnet && this.tailnet.state; return ["starting", "needs_login", "needs_approval", "certificate", "no_https", "failed"].includes(s); },
      tailnetStatusLine() {
        const t = this.tailnet || {};
        return {
          starting: ["Starting", "Mainspring is starting its device"],
          needs_login: ["Waiting for you to sign in", "Approve Mainspring in Tailscale to finish"],
          needs_approval: ["Waiting for an admin", "A tailnet admin needs to approve the device in Tailscale"],
          certificate: ["Getting an HTTPS certificate", t.error || "This can take a minute"],
          no_https: ["HTTPS is off for your tailnet", "Turn on HTTPS certificates in Tailscale's DNS settings"],
          failed: ["Couldn't start", t.error || "Try again"],
        }[t.state] || ["", ""];
      },
      openTailnet() {
        const t = this.tailnet || {};
        this.tn = { name: t.hostname || "mainspring", authKey: "", showKey: false, busy: false, error: "" };
        this.openDialog("tailnet", {});
      },
      async startTailnet() {
        this.tn.busy = true; this.tn.error = "";
        try { this.tailnet = await api("POST", "/api/tailnet/start", { hostname: this.tn.name.trim().toLowerCase(), auth_key: this.tn.showKey ? this.tn.authKey.trim() : "" }); }
        catch (e) { this.tn.error = e.message; }
        this.tn.busy = false;
      },
      async cancelTailnet() {
        if (this.tailnet && ["starting", "needs_login"].includes(this.tailnet.state)) {
          try { this.tailnet = await api("POST", "/api/tailnet/cancel"); } catch { /* closing anyway */ }
        }
        this.closeDialog();
      },
      async checkTailnet() {
        this.tn.busy = true;
        try { this.tailnet = await api("POST", "/api/tailnet/check"); } catch (e) { T.err("Couldn't check", e.message); }
        this.tn.busy = false;
      },
      async openTailnetAddress() {
        const tab = window.open("about:blank", "_blank");
        try { const r = await api("POST", "/api/tailnet/open"); if (tab) tab.location = r.url; else location.href = r.url; }
        catch (e) { if (tab) tab.close(); T.err("Couldn't open it", e.message); }
      },
      async removeTailnet() {
        const t = this.tailnet || {};
        const ok = await this.confirm("Remove Mainspring from your tailnet?", `Mainspring leaves ${this.esc(t.tailnet || "your tailnet")}, and <span class="mono strong">${this.esc(t.url || "its address")}</span> stops working. You can add it again later`, "Remove from tailnet");
        if (!ok) return;
        try { this.tailnet = await api("DELETE", "/api/tailnet"); T.ok("Mainspring left your tailnet"); }
        catch (e) { T.err("Couldn't remove it", e.message); }
      },
      tailnetQR() { return this.tailnet && this.tailnet.auth_url ? "/api/tailnet/qr.svg?u=" + encodeURIComponent(this.tailnet.auth_url) : ""; },

      // ----- what's new and updates -----
      async loadUpdates() {
        try { this.updates = await api("GET", "/api/updates"); } catch { return; }
        // "What's new" lights up once after Mainspring moves to a new version.
        // A first visit just remembers the version.
        const cur = this.updates.current, key = "ms.seenVersion";
        if (!cur || cur === "dev") return;
        const seen = localStorage.getItem(key);
        if (!seen) localStorage.setItem(key, cur);
        this.unseen = !!seen && seen !== cur;
      },
      async openWhatsNew() {
        this.openDialog("whatsnew", {});
        if (this.updates && this.updates.current) localStorage.setItem("ms.seenVersion", this.updates.current);
        this.unseen = false;
        if (!this.changelog) { try { this.changelog = await api("GET", "/api/changelog"); } catch (e) { this.changelog = { releases: [], error: e.message }; } }
      },
      async checkUpdates() {
        this.checking.updates = true;
        try {
          this.updates = await api("POST", "/api/updates/check");
          if (this.updates.error) T.err("Couldn't check for updates", this.updates.error);
          else if (this.updates.available) T.ok(`Mainspring ${this.updates.latest.version} is out`);
          else T.ok("Mainspring is up to date");
        } catch (e) { T.err("Couldn't check for updates", e.message); }
        this.checking.updates = false;
      },
      mcpSetup() {
        const url = this.endpoint.replace(/\/v1\/?$/, "") + "/mcp";
        return [
          { app: "Claude Code", cmd: `claude mcp add --transport http mainspring ${url} --header "Authorization: Bearer $MAINSPRING_KEY"` },
          { app: "Codex (~/.codex/config.toml)", cmd: `[mcp_servers.mainspring]\nurl = "${url}"\nbearer_token_env_var = "MAINSPRING_KEY"` },
          { app: "pi", cmd: `pi mcp add mainspring --url ${url} --bearer-token-env-var MAINSPRING_KEY` },
        ];
      },
      updateSteps() {
        const u = this.updates;
        if (!u || !u.latest) return null;
        switch (u.install) {
          case "umbrel": return { text: "Open the Umbrel App Store and update Mainspring there. The update reaches the store shortly after the release." };
          case "docker": return { text: "Pull the new image and restart the container:", cmd: "docker compose pull && docker compose up -d" };
          default: return { text: "Download the new binary from the release page and replace the old one, then restart Mainspring." };
        }
      },
      // Light Markdown for release notes: `code`, **bold** and https links, after escaping.
      md(s) {
        return this.esc(s)
          .replace(/`([^`]+)`/g, '<span class="mono">$1</span>')
          .replace(/\*\*([^*]+)\*\*/g, "<b>$1</b>")
          .replace(/\[([^\]]+)\]\((https:\/\/[^)\s]+)\)/g, '<a href="$2" target="_blank" rel="noopener">$1</a>');
      },
      noteItems(text) {
        return (text || "").split("\n").map((l) => l.trim()).filter((l) => /^[-*] /.test(l)).map((l) => l.slice(2).replace(/^[0-9a-f]{7,40}\s+/, "")); // older notes list commits
      },

      // ----- data -----
      async loadPool() {
        try { this.pool = await api("GET", "/api/pool"); this.poolError = ""; } catch (e) { this.poolError = e.message; }
      },
      async loadSessions() { try { this.sessions = await api("GET", "/api/sessions"); this.sessionsError = ""; } catch (e) { this.sessionsError = e.message; } },
      async loadKeys() { try { this.keys = await api("GET", "/api/keys"); this.keysError = ""; } catch (e) { this.keysError = e.message; } },
      // A live update refreshes in place; anything else rereads the hash.
      loadMeter(live) { return Meter.load({ live }); },
      mountMeter(el) { Meter.mount(el, this); },

      // ----- the usage picture (Meter, Share) -----
      openShare({ span, metric, today }) {
        this.openDialog("share", { span, metric, today, cost: true, models: true, state: "loading", alt: "" });
        this.$nextTick(() => this.drawShare());
      },
      setShare(change) {
        Object.assign(this.dialog, change);
        this.drawShare();
      },
      get canCopyImage() { return !!(navigator.clipboard && navigator.clipboard.write && window.ClipboardItem); },
      async drawShare() {
        const d = this.dialog, { span } = d;
        const waiting = setTimeout(() => { if (d.span === span) d.state = "loading"; }, 150); // a cached span redraws without a flash
        try {
          const loaded = await Meter.Picture.load(span, d.today);
          if (this.dialog !== d || d.span !== span) return;
          const empty = !loaded.data.totals.requests;
          if (!empty) d.alt = Meter.Picture.draw(document.getElementById("share-canvas"), loaded, { metric: d.metric, cost: d.cost, models: d.models });
          d.drawn = span;
          d.state = empty ? "empty" : "ready";
        } catch (e) {
          if (this.dialog === d && d.span === span) { d.state = "error"; d.error = e.message; }
        } finally { clearTimeout(waiting); }
      },
      sharePNG() {
        return new Promise((resolve, reject) => document.getElementById("share-canvas").toBlob((b) => (b ? resolve(b) : reject(new Error("The browser couldn't make the image"))), "image/png"));
      },
      // The clipboard gets the promise, not the finished image: Safari only
      // allows the write while the click is being handled.
      async copyShare(el) {
        try { await navigator.clipboard.write([new ClipboardItem({ "image/png": this.sharePNG() })]); }
        catch { T.err("Couldn't copy the image", "Download it instead"); return; }
        this.showCopied("the image", el);
      },
      async downloadShare() {
        const name = `mainspring-${this.dialog.span}-to-${this.dialog.today}.png`;
        try { saveFile(await this.sharePNG(), name); }
        catch (e) { T.err("Couldn't download the image", e.message); }
      },
      async loadSources() {
        if (!this.pool) this.loadPool();
        const usage = api("GET", "/api/meter?range=30d").then((u) => { this.usage30 = u; }).catch(() => {});
        try { this.models = await api("GET", "/api/models"); this.modelsError = ""; } catch (e) { this.modelsError = e.message; }
        await usage;
      },
      // The Sources page's "Last 30 days" cell: requests and a sparkline,
      // linking to the Meter narrowed to that row.
      usageCell(dim, id) {
        const rows = this.usage30 && this.usage30.groups[dim];
        if (!rows) return "";
        const row = rows.find((r) => r.id === id);
        if (!row || !row.totals.requests) return '<span class="usage-link"><span class="num muted">–</span></span>';
        const vals = row.trend.map((p) => p.requests), max = Math.max(...vals, 1), w = 64, h = 16;
        const step = vals.length > 1 ? (w - 2) / (vals.length - 1) : 0;
        const d = vals.map((v, i) => `${i ? "L" : "M"}${(1 + i * step).toFixed(1)},${(h - 1.5 - (v / max) * (h - 3)).toFixed(1)}`).join("");
        return `<a class="usage-link" href="#/meter?range=30d&amp;${dim}=${encodeURIComponent(id)}" title="Open in the Meter"><span class="num">${fmt.int(row.totals.requests)}</span><svg width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" aria-hidden="true"><path d="${d}"/></svg></a>`;
      },
      async loadSettings() {
        try { this.settings = await api("GET", "/api/settings"); this.settingsError = ""; } catch (e) { this.settingsError = e.message; }
        this.loadTailnet();
        try { this.authKeys = (await api("GET", "/api/auth/keys")).keys || []; } catch { this.authKeys = []; }
      },

      // ----- pool helpers -----
      get attention() { return this.pool ? this.pool.attention : 0; },
      get liveSessions() { return this.pool ? this.pool.sessions : 0; },
      groupReason(g) {
        const next = g.accounts.find((a) => a.id === g.next_up);
        if (!next) {
          return g.back_at ? `Every ${g.name} account is out. The first one is back ${fmt.in(g.back_at, this.now)}, at ${fmt.clock(g.back_at)}` : `No ${g.name} account can take new sessions`;
        }
        const w = next.long || next.short;
        if (!w || w.left == null) return `<b>${this.esc(next.label)}</b> goes first. Mainspring hasn't read its limits yet`;
        const when = w.resets_at ? `its ${noun(w.label)} limit resets ${fmt.in(w.resets_at, this.now)}` : `its ${noun(w.label)} limit`;
        return `<b>${this.esc(next.label)}</b> goes first: ${when}, ${fmt.pct(w.left)} left`;
      },
      statusOf(a, g) {
        const codexNeutral = g && g.provider !== "claude";
        switch (a.status) {
          case "next": return { mark: codexNeutral ? MARK.nextNeutral : MARK.next, cls: codexNeutral ? "next-neutral" : "next", text: "Next up" };
          case "needs_sign_in": return { mark: MARK.needs, cls: "needs", text: "Needs sign-in" };
          case "benched": return { mark: MARK.benched, cls: "quiet", text: "Benched" };
          case "cooling": return { mark: MARK.cooling, cls: "", text: a.cool_until ? "Cooling until " + fmt.clock(a.cool_until) : "Cooling" };
        }
        if (a.stale) return { mark: MARK.stale, cls: "quiet", text: "Stale" };
        return { mark: MARK.active, cls: "", text: "Active" };
      },
      isAccent(a, g) { return a.status === "next" && g && g.provider === "claude"; },
      rowMessage(a) {
        if (a.status === "needs_sign_in") return `${PROVIDERS[a.provider]?.name || a.provider} rejected its refresh token${a.sign_in_at ? " at " + fmt.clock(a.sign_in_at) : ""}, so no sessions go here`;
        if (a.status === "benched") return a.benched_at ? `You took it out of rotation on ${fmt.day(a.benched_at)}` : "You took it out of rotation";
        return "";
      },
      lane(a) {
        const w = a.long;
        const W = 204, now = this.now, end = laneEnd(now);
        const x = (t) => Math.max(0, Math.min(W, ((t - now) / (end - now)) * W));
        if (!w || !w.resets_at) return { svg: "", label: "", x: 0 };
        const rx = Math.max(3, x(w.resets_at));
        const left = w.left == null ? 0 : w.left;
        const fill = (rx * left) / 100;
        const cooling = a.status === "cooling" && w.spent;
        const color = this.isAccent(a, { provider: a.provider }) ? "#3B9BFF" : a.stale ? "#737373" : "#A1A1A1";
        const pin = this.isAccent(a, { provider: a.provider }) ? "#3B9BFF" : a.stale ? "#737373" : "#A1A1A1";
        let ticks = "";
        for (const d of axisDays(now).days) ticks += `<rect x="${x(d.start).toFixed(1)}" y="5" width="1" height="10" fill="#363636"/>`;
        const hatch = cooling ? `<defs><pattern id="h${a.id}" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="1.5" height="4" fill="#737373"/></pattern></defs><rect x="0" y="7" width="${rx}" height="6" rx="3" fill="url(#h${a.id})"/>` : "";
        const svg = `<svg width="${W}" height="20" viewBox="0 0 ${W} 20" aria-hidden="true"><rect x="0" y="3" width="1" height="14" fill="#737373"/>${ticks}<rect x="0" y="7" width="${rx}" height="6" rx="3" fill="#363636"/>${cooling ? hatch : fill > 0 ? `<rect x="0" y="7" width="${Math.max(3, fill)}" height="6" rx="3" fill="${color}"/>` : ""}<rect x="${rx - 1}" y="3" width="2" height="14" rx="1" fill="${pin}"/></svg>`;
        return { svg, label: fmt.in(w.resets_at, now), x: rx + 8 };
      },
      axis() {
        const now = this.now, end = laneEnd(now), W = 204;
        return axisDays(now).days.map((d) => ({ label: d.label, x: Math.max(16, Math.min(W - 4, ((d.mid - now) / (end - now)) * W)) }));
      },
      shortHeader(g) { const a = g.accounts.find((x) => x.short); return a ? cap(noun(a.short.label)) + " left" : "Short window left"; },
      longHeader(g) { const a = g.accounts.find((x) => x.long); return a ? cap(noun(a.long.label)) + " left" : "Long window left"; },
      shortRel(a) {
        const w = a.short;
        if (!w) return "—";
        if (w.left === 100 && (!w.resets_at || w.resets_at < this.now)) return "Full";
        return w.resets_at ? fmt.in(w.resets_at, this.now) : "—";
      },
      async setRotation(a, on) {
        const before = a.in_rotation;
        a.in_rotation = on;
        try {
          await api("POST", `/api/accounts/${a.id}/rotation`, { on });
          T.ok(on ? `${a.label} is back in rotation` : `Took ${a.label} out of rotation`);
          this.loadPool();
          if (this.drawer === a.id) this.openDrawer(a.id, true);
        } catch (e) { a.in_rotation = before; T.err(`Couldn't change ${a.label}`, e.message); }
      },
      async check(a) {
        if (this.checking[a.id]) return;
        this.checking[a.id] = true;
        const name = PROVIDERS[a.provider]?.name || a.provider;
        const id = T.busy(`Checking ${a.label}`, `Asking ${name} for its current limits`);
        try {
          const res = await api("POST", `/api/accounts/${a.id}/check`);
          const acct = res.account, w = acct.long || acct.short;
          T.done(id, "success", `${a.label} is up to date`, w && w.left != null ? `${fmt.pct(w.left)} of the ${w.label} limit left${w.resets_at ? ", resets " + fmt.in(w.resets_at) : ""}` : undefined);
          this.loadPool();
          if (this.drawer === a.id) this.openDrawer(a.id, true);
        } catch (e) {
          T.done(id, "error", `Couldn't check ${a.label}`, e.message);
        } finally { this.checking[a.id] = false; }
      },
      // Resets refill an account's limits early. Spending one can't be undone,
      // so it asks first. Until the provider has answered, the attempt keeps its
      // request id: using that reset again sends the same one, and the provider
      // spends nothing more for a request it has already seen.
      resetLine(g) {
        const parts = [];
        if (!g.usable && g.blocked) parts.push(g.blocked);
        else if (g.clears && g.clears.length) parts.push("Refills " + refillsText(g.clears));
        if (g.expires_at) parts.push((g.left > 1 ? "First expires " : "Expires ") + fmt.day(g.expires_at));
        return parts.join(" · ");
      },
      // The reset to offer on a resting account: one that refills the limit
      // that ran out and as little else as possible, expiring soonest.
      bestReset(a) {
        const usable = a && a.resets ? a.resets.grants.filter((g) => g.usable) : [];
        const fits = (g) => !a.cool_window || !g.clears || !g.clears.length || g.clears.includes(a.cool_window);
        const width = (g) => (g.clears && g.clears.length) || 99;
        return usable.filter(fits).sort((x, y) => width(x) - width(y) || (x.expires_at || Infinity) - (y.expires_at || Infinity))[0] || null;
      },
      async useReset(a, g) {
        const left = g.left > 1 ? `${fmt.plural(g.left - 1, "reset", "resets")} of this kind ${g.left === 2 ? "stays" : "stay"}.` : "It's the last one of this kind.";
        const ok = await this.confirm(`Use a reset on ${a.label}?`, `Mainspring spends one ${this.esc(g.label.toLowerCase())}, and ${this.esc(refillsText(g.clears, "its limits"))} ${g.clears && g.clears.length === 1 ? "refills" : "refill"} now. ${left}`, "Use reset", false);
        if (!ok || this.resetting[a.id]) return;
        this.resetting[a.id] = true;
        const key = a.id + "|" + (g.id || "");
        const requestId = this.resetRetry && this.resetRetry.key === key ? this.resetRetry.id : newRequestId();
        this.resetRetry = { key, id: requestId };
        const id = T.busy(`Using a reset on ${a.label}`, `Asking ${PROVIDERS[a.provider]?.name || a.provider} to refill its limits`);
        try {
          const res = await api("POST", `/api/accounts/${a.id}/resets/use`, { reset_id: g.id || "", request_id: requestId });
          this.resetRetry = null;
          T.done(id, "success", `Used a reset on ${a.label}`, res.cleared && res.cleared.length ? cap(refillsText(res.cleared)) + (res.cleared.length > 1 ? " are full again" : " is full again") : undefined);
          this.loadPool();
          if (this.drawer === a.id) this.drawerData = res;
        } catch (e) {
          // 400 and 409 mean nothing was spent; anything else may have been.
          if (e.status === 400 || e.status === 409) this.resetRetry = null;
          T.done(id, "error", `Couldn't use a reset on ${a.label}`, e.message);
          if (this.drawer === a.id) this.openDrawer(a.id, true);
        } finally {
          this.resetting[a.id] = false;
        }
      },
      async openDrawer(id, quiet) {
        this.drawer = id;
        try { this.drawerData = await api("GET", `/api/accounts/${id}`); }
        catch (e) { if (!quiet) T.err("Couldn't open that account", e.message); this.drawer = null; }
      },
      closeDrawer() { this.drawer = null; this.drawerData = null; },

      // ----- dialogs -----
      openDialog(kind, state = {}) { this.dialog = { kind, busy: false, error: "", ...state }; },
      closeDialog() {
        const d = this.dialog;
        if (d && d.kind === "login" && d.provider && (d.provider === "claude" || d.provider === "codex") && !d.done) api("POST", `/api/login/${d.provider}/cancel`).catch(() => {});
        if (d && d.pollTimer) clearInterval(d.pollTimer);
        this.dialog = null;
        setTimeout(() => this.flush(), 0);
      },
      async confirm(title, body, action, danger = true) {
        return new Promise((resolve) => { this.openDialog("confirm", { title, body, action, danger, resolve }); });
      },
      answer(ok) { const r = this.dialog && this.dialog.resolve; this.dialog = null; if (r) r(ok); setTimeout(() => this.flush(), 0); },

      // Add account
      addAccount() { this.openDialog("choose"); },
      async startLogin(provider) {
        if (provider === "openai") return this.openDialog("openai", { name: "", base_url: "", key: "" });
        if (provider === "opencode" || provider === "google") return this.openDialog("secret", { provider, secret: "" });
        const d = { provider, mode: "browser", start: null, callback: "", secret: "", done: false };
        this.openDialog("login", d);
        if (provider === "cursor") return; // choose a mode first
        // Away from the hub itself, a redirect to localhost can't reach Mainspring,
        // so Claude shows a code to paste back instead.
        const local = ["localhost", "127.0.0.1", "[::1]"].includes(location.hostname);
        await this.beginLogin(provider === "claude" && !local ? "copy_code" : "");
      },
      async beginLogin(mode) {
        const d = this.dialog;
        if (!d) return;
        d.error = ""; d.busy = true; d.start = null;
        try {
          d.start = await api("POST", `/api/login/${d.provider}/start`, { mode: mode || "" });
          if (d.start.kind === "code") {
            if (d.start.url) window.open(d.start.url, "_blank", "noopener");
          } else if (d.start.kind === "callback" || d.start.kind === "redirect") {
            if (d.start.url) window.open(d.start.url, "_blank", "noopener");
            d.pollTimer = setInterval(() => this.pollLogin(), 1500);
          } else if (d.start.kind === "device") {
            if (d.provider === "cursor" && d.start.url) window.open(d.start.url, "_blank", "noopener");
            this.waitDevice();
          }
        } catch (e) { d.error = e.message; }
        d.busy = false;
      },
      async pollLogin() {
        const d = this.dialog;
        if (!d || d.kind !== "login" || !d.start) return;
        try {
          const st = await api("GET", `/api/login/${d.provider}/status?state=${encodeURIComponent(d.start.state || "")}`);
          if (st.done) {
            clearInterval(d.pollTimer);
            if (st.error) { d.error = st.error; return; }
            this.loginDone(d.provider, st.label, st.updated);
          }
        } catch { /* keep polling */ }
      },
      async finishCallback() {
        const d = this.dialog;
        d.error = ""; d.busy = true;
        try { const res = await api("POST", `/api/login/${d.provider}/finish`, { callback: d.callback }); this.loginDone(d.provider, res.label, res.updated); }
        catch (e) { d.error = e.message; }
        if (this.dialog) this.dialog.busy = false;
      },
      async waitDevice() {
        const d = this.dialog;
        try {
          const res = await api("POST", `/api/login/${d.provider}/device`, { device_code: d.start.state || "" });
          if (this.dialog === d) this.loginDone(d.provider, res.label, res.updated);
        } catch (e) { if (this.dialog === d) d.error = e.message; }
      },
      async submitSecret() {
        const d = this.dialog;
        d.error = ""; d.busy = true;
        try { const res = await api("POST", `/api/login/${d.provider}/secret`, { secret: d.secret }); this.loginDone(d.provider, res.label, res.updated); }
        catch (e) { d.error = e.message; }
        if (this.dialog) this.dialog.busy = false;
      },
      async submitOpenAI() {
        const d = this.dialog;
        d.error = ""; d.busy = true;
        try { const res = await api("POST", "/api/sources/openai", { name: d.name, base_url: d.base_url, key: d.key }); this.loginDone("openai", res.label, false); }
        catch (e) { d.error = e.message; }
        if (this.dialog) this.dialog.busy = false;
      },
      loginDone(provider, label, updated) {
        if (this.dialog) { this.dialog.done = true; if (this.dialog.pollTimer) clearInterval(this.dialog.pollTimer); }
        this.dialog = null;
        T.ok(updated ? `Signed ${label} in again` : `Added ${label}`, updated ? "It was already in the pool, so Mainspring updated it" : undefined);
        this.loadPool();
        if (this.route === "sources") this.loadSources();
      },
      slugPreview(name) { return (name || "name").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") || "name"; },

      async removeAccount(a) {
        const ok = await this.confirm(`Disconnect ${a.label}?`, `Mainspring signs out of this ${PROVIDERS[a.provider]?.name || ""} account and deletes its tokens.${a.sessions ? ` Its ${fmt.plural(a.sessions, "live session", "live sessions")} move to another account.` : ""} To stop new sessions without signing out, take it out of rotation instead`, "Disconnect");
        if (!ok) return;
        try { await api("DELETE", `/api/accounts/${a.id}`); this.closeDrawer(); T.ok(`Disconnected ${a.label}`); this.loadPool(); if (this.route === "sources") this.loadSources(); }
        catch (e) { T.err(`Couldn't disconnect ${a.label}`, e.message); }
      },
      async renameAccount(a) {
        const d = { title: "Rename account", value: a.label, onSave: async (v) => {
          await api("POST", `/api/accounts/${a.id}/rename`, { name: v });
          T.ok("Renamed to " + v); this.loadPool(); this.openDrawer(a.id, true);
        } };
        this.openDialog("rename", d);
      },
      async saveRename() {
        const d = this.dialog;
        d.busy = true; d.error = "";
        try { await d.onSave(d.value.trim()); this.dialog = null; } catch (e) { d.error = e.message; d.busy = false; }
      },

      // ----- keys -----
      newKey() { this.openDialog("newkey", { name: "", scope: [], models: "", cap: "" }); },
      toggleScope(p) { const s = this.dialog.scope; const i = s.indexOf(p); if (i >= 0) s.splice(i, 1); else s.push(p); },
      async createKey() {
        const d = this.dialog;
        d.busy = true; d.error = ""; d.fieldError = "";
        try {
          const res = await api("POST", "/api/keys", { name: d.name.trim(), providers: d.scope, models: d.models, daily_cap: d.cap || undefined });
          this.openDialog("keycreated", { secret: res.secret, key: res.key, tab: "claude", copied: false });
          this.loadKeys();
        } catch (e) {
          if (e.code === "name_taken" || e.code === "name_invalid") { d.fieldError = e.message; } else if (e.code === "cap_invalid") { d.capError = e.message; } else { d.error = e.message; }
          d.busy = false;
        }
      },
      async revokeKey(k) {
        const ok = await this.confirm(`Revoke ${k.name}?`, `Mainspring refuses <span class="mono strong">${this.esc(k.prefix)}…</span> from now on${k.sessions ? `, so its ${fmt.plural(k.sessions, "live session ends", "live sessions end")} at the next request` : ""}. You can't undo this`, `Revoke ${k.name}`);
        if (!ok) return;
        try { await api("POST", `/api/keys/${k.id}/revoke`); T.ok(`Revoked ${k.name}`, k.sessions ? `Its ${fmt.plural(k.sessions, "session ends", "sessions end")} at the next request` : undefined); this.loadKeys(); }
        catch (e) { T.err(`Couldn't revoke ${k.name}`, e.message); }
      },
      snippet(tab, secret) {
        const origin = location.origin;
        if (tab === "claude") return `{\n  "env": {\n    "ANTHROPIC_BASE_URL": "${origin}",\n    "ANTHROPIC_AUTH_TOKEN": "${secret}"\n  }\n}`;
        if (tab === "codex") return `model_provider = "mainspring"\n\n[model_providers.mainspring]\nname = "Mainspring"\nbase_url = "${origin}/v1"\nwire_api = "responses"\nrequires_openai_auth = false\nsupports_websockets = true\nexperimental_bearer_token = "${secret}"`;
        return `Base URL   ${origin}/v1\nAPI key    ${secret}`;
      },
      snippetPath(tab) { return tab === "claude" ? "Merge into ~/.claude/settings.json" : tab === "codex" ? "Add to ~/.codex/config.toml" : "Any tool that speaks the OpenAI API"; },

      // ----- settings -----
      // The first signed-in visit sets Mainspring's timezone to this browser's.
      async seedTimezone() {
        if (this.tzSeeded || !TZ) return;
        this.tzSeeded = true;
        try {
          const s = this.settings || await api("GET", "/api/settings");
          if (!s.timezone) {
            this.settings = await api("PUT", "/api/settings", { timezone: TZ });
            // Pages already loaded counted days in UTC; count them again in this timezone.
            if (this.route === "meter" || this.route === "sources") this.load(this.route, true);
          }
        } catch { this.tzSeeded = false; }
      },
      // Every IANA zone the browser knows, grouped by region, with its current UTC offset.
      timezoneGroups() {
        if (this._tzGroups) return this._tzGroups;
        let names = [];
        try { names = Intl.supportedValuesOf("timeZone"); } catch { names = []; }
        if (!names.includes("UTC")) names.push("UTC");
        const cur = this.settings && this.settings.timezone;
        if (cur && !names.includes(cur)) names.push(cur);
        const offset = (z) => {
          try {
            const p = new Intl.DateTimeFormat("en-US", { timeZone: z, timeZoneName: "longOffset" }).formatToParts(new Date());
            const v = (p.find((x) => x.type === "timeZoneName") || {}).value || "";
            return v === "GMT" ? "UTC" : v.replace("GMT", "UTC");
          } catch { return ""; }
        };
        const groups = {};
        for (const z of names.sort()) {
          const region = z.includes("/") ? z.split("/")[0] : "Other";
          const city = (z.includes("/") ? z.slice(region.length + 1) : z).replace(/_/g, " ").replace(/\//g, " / ");
          (groups[region] ||= []).push({ value: z, label: city + " (" + offset(z) + ")" });
        }
        this._tzGroups = Object.keys(groups).sort().map((r) => ({ region: r, zones: groups[r] }));
        return this._tzGroups;
      },
      async saveSetting(patch, msg) {
        try { this.settings = await api("PUT", "/api/settings", patch); if (msg) T.ok(msg); }
        catch (e) { T.err("Couldn't save that setting", e.message); this.loadSettings(); }
      },
      async setUsageRetention(days, el) {
        const cur = this.settings.usage_retain_days || 0;
        if (days && (!cur || days < cur)) {
          const span = days === 365 ? "1 year" : `${days} days`;
          const ok = await this.confirm(`Delete usage older than ${span}?`, `Mainspring deletes requests older than ${span} from the Meter, Failed requests and each key's usage, now and as they age. You can't undo this`, "Delete older usage");
          if (!ok) { el.value = String(cur); return; }
        }
        this.saveSetting({ usage_retain_days: days });
      },
      async createHubKey() {
        try { const res = await api("POST", "/api/settings/hub-key"); this.settings = res.settings; this.openDialog("hubkey", { secret: res.secret }); }
        catch (e) { T.err("Couldn't create a management key", e.message); }
      },
      async removeHubKey() {
        const ok = await this.confirm("Delete the management key?", "Dashboards that use it stop seeing your limits. You can create a new one any time", "Delete key");
        if (!ok) return;
        try { this.settings = await api("DELETE", "/api/settings/hub-key"); T.ok("Deleted the management key"); } catch (e) { T.err("Couldn't delete it", e.message); }
      },
      addSignInKey(keyKind) { this.openDialog("addkey", { keyKind, name: "", waiting: false }); },
      async submitSignInKey() {
        const d = this.dialog;
        d.error = ""; d.waiting = true;
        try {
          const res = await registerKey(d.keyKind, d.name.trim());
          this.dialog = null;
          await this.loadSettings(); await this.loadAuth();
          T.ok(`Added ${res.key.name}`, `You have ${fmt.plural(this.authKeys.length, "sign-in key", "sign-in keys")}`);
        } catch (e) {
          d.waiting = false;
          d.error = webauthnCancelled(e) ? "The browser closed the key prompt. Try again" : e.message;
        }
      },
      async removeSignInKey(k) {
        const ok = await this.confirm(`Remove ${k.name}?`, "You won't be able to sign in with it any more", "Remove key");
        if (!ok) return;
        try { await api("DELETE", `/api/auth/keys/${k.id}`); T.ok(`Removed ${k.name}`); this.loadSettings(); this.loadAuth(); }
        catch (e) { T.err(`Couldn't remove ${k.name}`, e.code === "last_key" ? "It's your last key. Add another one first" : e.message); }
      },
      async renameSignInKey(k) {
        this.openDialog("rename", { title: "Rename key", value: k.name, onSave: async (v) => { await api("POST", `/api/auth/keys/${k.id}/rename`, { name: v }); T.ok("Renamed to " + v); this.loadSettings(); } });
      },
      async setRequireKey(on) {
        try { await api("PUT", "/api/auth/require-key", { on }); await this.loadAuth(); T.ok(on ? "The panel now asks for your key" : "The panel relies on Umbrel's login"); }
        catch (e) { T.err("Couldn't change that", e.message); }
      },
      async lock() {
        try { await api("POST", "/api/auth/logout"); } catch { /* ignore */ }
        await this.loadAuth();
      },

      // ----- sign-in and setup -----
      async signIn() {
        this.authBusy = true; this.authError = "";
        try { await signInWithKey(); await this.loadAuth(); this.go(); }
        catch (e) { this.authError = webauthnCancelled(e) ? "" : e.code === "key_not_added" ? "That key isn't added to this Mainspring" : e.message; }
        this.authBusy = false;
      },
      async verifySetup() {
        this.setup.error = "";
        try { await api("POST", "/api/auth/setup/verify", { code: this.setup.code }); this.setup.verified = true; this.setup.step = 2; }
        catch (e) { this.setup.error = e.message; }
      },
      async setupKey(kind, backup) {
        const name = (backup ? this.setup.backupName : this.setup.name).trim();
        if (!name) { this.setup.error = "Give the key a name so you can tell your keys apart"; return; }
        this.setup.error = ""; this.authBusy = true;
        try {
          await registerKey(kind, name);
          await this.loadAuth();
          if (backup) { this.setup.step = 4; this.go(); }
          else this.setup.step = 3;
        } catch (e) { this.setup.error = webauthnCancelled(e) ? "The browser closed the key prompt. Try again" : e.message; }
        this.authBusy = false;
      },
      finishSetup() { this.setup.step = 4; this.go(); },
      get gateView() {
        if (!this.auth) return this.authError ? "error" : "loading";
        if (this.auth.signedIn && this.setup.step !== 3) return "app";
        if (!this.auth.secureContext) return "insecure";
        if (this.auth.setupNeeded || this.setup.step === 2 || this.setup.step === 3) return "setup";
        return "signin";
      },

      // ----- misc -----
      // Copying confirms on the button itself: its icon turns into a check for a
      // moment. A toast is only the fallback for a button without an icon.
      async copy(text, what, el) {
        el = el || (window.event && window.event.currentTarget);
        try { await navigator.clipboard.writeText(text); }
        catch { T.err("Couldn't copy", "Select the text and copy it yourself"); return; }
        this.showCopied(what, el);
      },
      showCopied(what, el) {
        const status = document.getElementById("copy-status");
        if (status) status.textContent = `Copied ${what}`;
        const icon = el && el.querySelector && el.querySelector("svg");
        if (!icon) { T.ok(`Copied ${what}`); return; }
        const host = icon.parentElement;
        if (!host.classList.contains("copy-ico")) {
          host.classList.add("copy-ico");
          host.insertAdjacentHTML("beforeend", '<svg class="copy-check" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path pathLength="1" d="M20 6 9 17l-5-5"/></svg>');
        }
        el.classList.add("is-copied");
        clearTimeout(el._copiedTimer);
        el._copiedTimer = setTimeout(() => el.classList.remove("is-copied"), 1600);
      },
      toggleShot() {
        this.shot = !this.shot;
        localStorage.setItem("ms.screenshot", this.shot ? "1" : "0");
        if (this.shot) Shot.enable(); else Shot.disable();
      },
      // What only this instance knows, for screenshot mode to blur.
      privateValues() {
        const host = (u) => { try { return new URL(u).hostname; } catch { return ""; } };
        const t = this.tailnet || {};
        return [
          location.hostname, host(t.url), (t.dns_name || "").replace(/\.$/, ""), t.auth_url, t.tailnet, t.user, t.ip,
          ...(t.peers || []).map((p) => p.name),
          ...(this.authKeys || []).map((k) => k.rpID),
          ...((this.pool && this.pool.others) || []).map((s) => host(s.base_url)),
          this.dialog && this.dialog.start && this.dialog.start.user_code,
        ];
      },
      esc(s) { return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]); },
      activityText(ev) {
        const d = ev.data || {}, b = (s) => `<b>${this.esc(s)}</b>`;
        switch (ev.kind) {
          case "limit": return `${b(d.account)} hit its ${this.esc(noun(d.window || "usage"))} limit` + (d.model ? ` for <span class="mono">${this.esc(d.model)}</span>.` : ".") + (d.moved ? ` Moved ${fmt.plural(d.moved, "session", "sessions")} to ${b(d.to)}` : (d.until ? ` Back ${fmt.in(d.until, ev.ts)}` : ""));
          case "moved": return `Moved ${fmt.plural(d.moved || 1, "session", "sessions")} from ${b(d.from)} to ${b(d.to)}`;
          case "sign_in": return `${PROVIDERS[ev.provider]?.name || ev.provider} rejected the refresh token for ${b(d.account)}. It needs you to sign in again`;
          case "all_out": return `Every ${PROVIDERS[ev.provider]?.name || ev.provider} account was out` + (d.back_at ? `. The first one is back ${fmt.in(d.back_at, ev.ts)}` : "");
          case "added": return d.updated ? `Signed ${b(d.account)} in again` : `Added ${b(d.account)}`;
          case "removed": return `Disconnected ${b(d.account)}`;
          case "benched": return d.in_rotation ? `Put ${b(d.account)} back in rotation` : `Took ${b(d.account)} out of rotation`;
          case "key_added": return `Created the key ${b(d.key)}`;
          case "key_revoke": return `Revoked the key ${b(d.key)}`;
          case "reset_used": return `Used a ${this.esc((d.reset || "reset").toLowerCase())} on ${b(d.account)}` + (d.cleared && d.cleared.length ? `. ${this.esc(cap(refillsText(d.cleared)))} ${d.cleared.length > 1 ? "are" : "is"} full again` : "");
        }
        return this.esc(ev.kind);
      },
      filteredModels() {
        if (!this.models) return [];
        const q = this.modelSearch.trim().toLowerCase();
        const src = this.modelSource;
        return this.models.models.filter((m) => (!q || m.id.toLowerCase().includes(q) || (m.name || "").toLowerCase().includes(q))
          && (!src || (src === "__off" ? !m.enabled : m.served_by === src)));
      },
      get modelsOff() { return this.models ? this.models.models.filter((m) => !m.enabled).length : 0; },
      // A turned-off model leaves /v1/models and is refused, so tools stop using it.
      async setModel(m, on) {
        m.enabled = on;
        try { this.models = await api("PUT", "/api/models/enabled", { id: m.id, on }); }
        catch (e) { m.enabled = !on; T.err(`Couldn't turn ${m.id} ${on ? "on" : "off"}`, e.message); }
      },
      modelSources() { return this.models ? [...new Set(this.models.models.map((m) => m.served_by).filter(Boolean))] : []; },
      dialogTitle() {
        const d = this.dialog; if (!d) return "";
        if (d.kind === "login" || d.kind === "secret") return "Add " + (PROVIDERS[d.provider]?.name || d.provider) + (d.kind === "secret" ? "" : " account");
        return "";
      },
    }));
  });
})();

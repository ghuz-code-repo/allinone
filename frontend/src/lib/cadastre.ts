// Cadastral number of a flat in Uzbekistan: 18 digits in the new form (resolution No. 555 of 09.09.2024),
// 21 digits in the old one that is still printed in people's documents.
const NEW = [2, 2, 2, 2, 2, 5, 3];
const OLD = [2, 2, 2, 2, 2, 4, 4, 3];

export const cadastreDigits = (v: string) => v.replace(/\D/g, "").slice(0, 21);
export const cadastreComplete = (v: string) => [18, 21].includes(v.replace(/\D/g, "").length);

// formatCadastre puts the colons in, so that the number can be typed on a digits-only keyboard.
export function formatCadastre(v: string) {
  const d = cadastreDigits(v);
  const out: string[] = [];
  let i = 0;
  for (const n of d.length > 18 ? OLD : NEW) {
    if (i >= d.length) break;
    out.push(d.slice(i, i + n));
    i += n;
  }
  return out.join(":");
}

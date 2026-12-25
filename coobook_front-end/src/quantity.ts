const fractionGlyphs: Record<string, [number, number]> = {
  "½": [1, 2],
  "⅓": [1, 3],
  "⅔": [2, 3],
  "¼": [1, 4],
  "¾": [3, 4],
  "⅕": [1, 5],
  "⅖": [2, 5],
  "⅗": [3, 5],
  "⅘": [4, 5],
  "⅙": [1, 6],
  "⅚": [5, 6],
  "⅛": [1, 8],
  "⅜": [3, 8],
  "⅝": [5, 8],
  "⅞": [7, 8],
};
const glyphs = Object.keys(fractionGlyphs).join("");
const leadingQuantity = new RegExp(
  `^(\\s*)(?:(\\d+)\\s*([${glyphs}])|([${glyphs}])|(?:(\\d+)\\s+)?(\\d+)([/⁄])(\\d+)|(\\d+(?:\\.\\d+)?))(.*)$`,
);
/** Ranges, and commas inside a number, can't be scaled by their first part alone. */
const continuesAmount = new RegExp(
  `^(?:\\s*(?:[-–—]\\s*|or\\s+|to\\s+)[\\d${glyphs}]|,\\d|[/⁄])`,
  "i",
);

type FractionStyle = "glyph" | "/" | "⁄";

function formatDecimal(value: number): string {
  return String(Number(value.toFixed(3)));
}

/** Write 0.75 as ¾ or 3/4, matching how the cook wrote the original amount. */
function formatFraction(value: number, style: FractionStyle): string {
  const whole = Math.floor(value + 0.001);
  const remainder = value - whole;
  if (Math.abs(remainder) < 0.001) return whole ? String(whole) : formatDecimal(value);
  const match = Object.entries(fractionGlyphs).find(
    ([, [top, bottom]]) => Math.abs(remainder - top / bottom) < 0.001,
  );
  if (!match) return formatDecimal(value);
  const [glyph, [top, bottom]] = match;
  if (style === "glyph") return `${whole || ""}${glyph}`;
  return `${whole ? `${whole} ` : ""}${top}${style}${bottom}`;
}

/** Scale a simple leading numeric amount while leaving prose and ranges intact. */
export function scaleQuantity(quantity: string, factor: number): string {
  if (!quantity || !Number.isFinite(factor) || factor <= 0 || factor === 1)
    return quantity;

  const match = quantity.match(leadingQuantity);
  if (!match) return quantity;

  const [, whitespace, glyphWhole, mixedGlyph, loneGlyph, whole, top, slash, bottom, plain, suffix] =
    match;
  if (continuesAmount.test(suffix)) return quantity;

  if (plain) return `${whitespace}${formatDecimal(Number(plain) * factor)}${suffix}`;

  const glyph = mixedGlyph ?? loneGlyph;
  const [numerator, denominator] = glyph
    ? fractionGlyphs[glyph]
    : [Number(top), Number(bottom)];
  if (!denominator) return quantity;
  const value = Number(glyphWhole ?? whole ?? 0) + numerator / denominator;
  const style = glyph ? "glyph" : (slash as FractionStyle);
  return `${whitespace}${formatFraction(value * factor, style)}${suffix}`;
}

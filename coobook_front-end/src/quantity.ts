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

interface Amount {
  whitespace: string;
  value: number;
  /** Null when the amount was not written as a fraction. */
  style: FractionStyle | null;
  suffix: string;
}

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

/** Read a simple leading numeric amount, or null for prose and ranges. */
function parseAmount(quantity: string): Amount | null {
  const match = quantity.match(leadingQuantity);
  if (!match) return null;

  const [, whitespace, glyphWhole, mixedGlyph, loneGlyph, whole, top, slash, bottom, plain, suffix] =
    match;
  if (continuesAmount.test(suffix)) return null;
  if (plain) return { whitespace, value: Number(plain), style: null, suffix };

  const glyph = mixedGlyph ?? loneGlyph;
  const [numerator, denominator] = glyph
    ? fractionGlyphs[glyph]
    : [Number(top), Number(bottom)];
  if (!denominator) return null;
  return {
    whitespace,
    value: Number(glyphWhole ?? whole ?? 0) + numerator / denominator,
    style: glyph ? "glyph" : (slash as FractionStyle),
    suffix,
  };
}

function formatAmount(value: number, style: FractionStyle | null): string {
  return style ? formatFraction(value, style) : formatDecimal(value);
}

/** Scale a simple leading numeric amount while leaving prose and ranges intact. */
export function scaleQuantity(quantity: string, factor: number): string {
  if (!quantity || !Number.isFinite(factor) || factor <= 0 || factor === 1)
    return quantity;
  const amount = parseAmount(quantity);
  if (!amount) return quantity;
  return `${amount.whitespace}${formatAmount(amount.value * factor, amount.style)}${amount.suffix}`;
}

const unitNames: Record<string, string> = {
  t: "tsp", teaspoon: "tsp", T: "tbsp", tbs: "tbsp", tablespoon: "tbsp",
  gram: "g", kilogram: "kg", ounce: "oz", pound: "lb",
  milliliter: "ml", millilitre: "ml", liter: "l", litre: "l",
};
const countedUnits = /^(cup|clove|can|tin|jar|packet|slice|sprig|stalk|stick|piece|head|handful|pinch|bunch)$/;

/** One name per unit, so "cups" adds to "cup" and "tablespoons" to "tbsp". */
function unitName(suffix: string): string {
  const unit = suffix.trim().replace(/\.$/, "");
  if (unit === "T") return "tbsp";
  const singular = unit.toLowerCase().replace(/^(pinch|bunch)es$/, "$1").replace(/^(\w{2,}[^s\W])s$/, "$1");
  return unitNames[singular] ?? singular;
}

/**
 * Add amounts that share a unit and list the rest, as in "3 cups + 200 g".
 * Units are never converted, and prose such as "to taste" is kept as written.
 */
export function addQuantities(quantities: string[]): string {
  const totals = new Map<string, { value: number; style: FractionStyle | null; written: string }>();
  for (const quantity of quantities.map((item) => item.trim()).filter(Boolean)) {
    const amount = parseAmount(quantity);
    const unit = amount ? unitName(amount.suffix) : "";
    const key = amount ? `unit:${unit}` : `text:${quantity.toLowerCase()}`;
    const total = totals.get(key);
    if (!total) {
      totals.set(key, { value: amount?.value ?? 0, style: amount?.style ?? null, written: quantity });
    } else if (amount) {
      const value = total.value + amount.value;
      const style = total.style ?? amount.style;
      const plural = value > 1 && countedUnits.test(unit) ? `${unit}${/ch$/.test(unit) ? "es" : "s"}` : unit;
      totals.set(key, { value, style, written: [formatAmount(value, style), plural].filter(Boolean).join(" ") });
    }
  }
  return [...totals.values()].map((total) => total.written).join(" + ");
}

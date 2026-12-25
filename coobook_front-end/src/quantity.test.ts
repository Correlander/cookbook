import test from "node:test";
import assert from "node:assert/strict";
import { addQuantities, scaleQuantity } from "./quantity.ts";

test("scales integer, decimal, fraction, and mixed-fraction amounts", () => {
  assert.equal(scaleQuantity("2 cups", 1.5), "3 cups");
  assert.equal(scaleQuantity("0.5 tsp", 2), "1 tsp");
  assert.equal(scaleQuantity("1/2 cup", 2), "1 cup");
  assert.equal(scaleQuantity("1 1/2 cups", 2), "3 cups");
});

test("leaves amounts without a simple numeric prefix and ranges unchanged", () => {
  assert.equal(scaleQuantity("to taste", 2), "to taste");
  assert.equal(scaleQuantity("1–2 cloves", 2), "1–2 cloves");
  assert.equal(scaleQuantity("1 or 2 pinches", 2), "1 or 2 pinches");
});

test("keeps the original quantity for an unchanged or invalid scale", () => {
  assert.equal(scaleQuantity("1 cup", 1), "1 cup");
  assert.equal(scaleQuantity("1 cup", 0), "1 cup");
  assert.equal(scaleQuantity("1 cup", Number.NaN), "1 cup");
});

test("scales fractions typed as one character and keeps that style", () => {
  assert.equal(scaleQuantity("½ cup", 2), "1 cup");
  assert.equal(scaleQuantity("½ cup", 1.5), "¾ cup");
  assert.equal(scaleQuantity("1½ cups", 2), "3 cups");
  assert.equal(scaleQuantity("1 ½ cups", 1.5), "2¼ cups");
  assert.equal(scaleQuantity("⅓ cup", 4), "1⅓ cup");
  assert.equal(scaleQuantity("¾", 3), "2¼");
});

test("answers a written fraction with a fraction when there is a common one", () => {
  assert.equal(scaleQuantity("1/2 cup", 1.5), "3/4 cup");
  assert.equal(scaleQuantity("1/3 cup", 2), "2/3 cup");
  assert.equal(scaleQuantity("1 1/2 cups", 1.5), "2 1/4 cups");
  assert.equal(scaleQuantity("1⁄2 cup", 0.5), "1⁄4 cup");
  assert.equal(scaleQuantity("1/2 cup", 0.7), "0.35 cup");
  assert.equal(scaleQuantity("1/0 cup", 2), "1/0 cup");
});

test("never scales only the first half of an amount", () => {
  assert.equal(scaleQuantity("½–1 cup", 2), "½–1 cup");
  assert.equal(scaleQuantity("¼ or ½ cup", 2), "¼ or ½ cup");
  assert.equal(scaleQuantity("1 to 2 cups", 2), "1 to 2 cups");
  assert.equal(scaleQuantity("1,5 dl", 2), "1,5 dl");
});

test("adds amounts that share a unit, however the unit is written", () => {
  assert.equal(addQuantities(["1 cup", "2 cups"]), "3 cups");
  assert.equal(addQuantities(["1 tablespoon", "2 tbsp"]), "3 tbsp");
  assert.equal(addQuantities(["200g", "300 grams"]), "500 g");
  assert.equal(addQuantities(["1 T", "1 t", "1 tsp"]), "1 T + 2 tsp");
  assert.equal(addQuantities(["2", "3"]), "5");
  assert.equal(addQuantities(["½ cup", "1 cup"]), "1½ cups");
  assert.equal(addQuantities(["1/3 cup", "1/3 cup"]), "2/3 cup");
  assert.equal(addQuantities(["1 pinch", "1 pinch"]), "2 pinches");
});

test("lists amounts it can't add instead of guessing", () => {
  assert.equal(addQuantities(["1 kg", "200 g"]), "1 kg + 200 g");
  assert.equal(addQuantities(["2 large", "1"]), "2 large + 1");
  assert.equal(addQuantities(["1–2 cloves", "1 clove"]), "1–2 cloves + 1 clove");
  assert.equal(addQuantities(["to taste", "To taste", ""]), "to taste");
  assert.equal(addQuantities(["1 (400 g) can", "2 cups, sifted"]), "1 (400 g) can + 2 cups, sifted");
  assert.equal(addQuantities([]), "");
});

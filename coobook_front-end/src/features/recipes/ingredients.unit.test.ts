import { expect, it } from "vitest";
import { parseIngredientLine } from "./ingredients.ts";

for (const [line, quantity, name, notes] of [
  ["2 cups flour, sifted", "2 cups", "flour", "sifted"],
  ["1 1/2 cups of milk", "1 1/2 cups", "milk", ""],
  ["½ tsp salt", "½ tsp", "salt", ""],
  ["1½ tbsp. sugar", "1½ tbsp.", "sugar", ""],
  ["200g butter, softened, cubed", "200g", "butter", "softened, cubed"],
  ["2-3 garlic cloves", "2-3", "garlic cloves", ""],
  ["3 large eggs", "3", "large eggs", ""],
  ["- Salt and pepper", "", "Salt and pepper", ""],
  ["2 lemons", "2", "lemons", ""],
  ["1 gingerbread house", "1", "gingerbread house", ""],
  ["2 to 3 garlic cloves", "2 to 3", "garlic cloves", ""],
  ["1⁄2 cup rice", "1⁄2 cup", "rice", ""],
  ["2 and 1/2 cups (285g) cake flour (spooned & leveled)", "2 1/2 cups", "cake flour", "285g, spooned & leveled"],
  ["3 cloves garlic ((minced))", "3 cloves", "garlic", "minced"],
  ["1 cup nuts (walnuts, pecans), toasted", "1 cup", "nuts (walnuts, pecans)", "toasted"],
  ["1 (400 g) can tomatoes", "1", "(400 g) can tomatoes", ""],
  ["(optional)", "", "(optional)", ""],
] as const) {
  it(`reads "${line}"`, () => {
    expect(parseIngredientLine(line)).toMatchObject({ quantity, name, notes });
  });
}

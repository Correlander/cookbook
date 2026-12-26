package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// recipePageDataHandler serves the schema.org description of a public recipe,
// as the piece of HTML that the web server puts in the recipe page. Other
// recipe apps read it there when someone gives them the page's link.
//
// It answers 200 with nothing for any recipe a signed-out visitor can't read.
// The web server would turn an error here into an error for the whole page,
// and that page is also how people open their private recipes.
type recipePageDataHandler struct {
	db     *sql.DB
	origin string
}

type schemaRecipe struct {
	Context      string       `json:"@context"`
	Type         string       `json:"@type"`
	Name         string       `json:"name"`
	URL          string       `json:"url"`
	Author       schemaPerson `json:"author,omitzero"`
	Description  string       `json:"description,omitempty"`
	Image        string       `json:"image,omitempty"`
	Published    string       `json:"datePublished"`
	Modified     string       `json:"dateModified"`
	Yield        string       `json:"recipeYield,omitempty"`
	PrepTime     string       `json:"prepTime,omitempty"`
	CookTime     string       `json:"cookTime,omitempty"`
	TotalTime    string       `json:"totalTime,omitempty"`
	Keywords     string       `json:"keywords,omitempty"`
	Ingredients  []string     `json:"recipeIngredient"`
	Instructions []schemaStep `json:"recipeInstructions"`
	// Measured holds each ingredient's amount, name and note apart, which the
	// standard has no place for. Cookbook sites read it. Other apps skip it and
	// use recipeIngredient.
	Measured []ingredient `json:"cookbookIngredients,omitempty"`
}

type schemaPerson struct {
	Type string `json:"@type"`
	Name string `json:"name"`
}

type schemaStep struct {
	Type string `json:"@type"`
	Text string `json:"text"`
	// These two are additions of our own, for other Cookbook sites.
	Minutes  int  `json:"cookbookMinutes,omitempty"`
	HandsOff bool `json:"cookbookHandsOff,omitempty"`
}

func (h recipePageDataHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	recipeID := r.URL.Query().Get("id")
	if !validPublicRecipeDetailID(recipeID) {
		return
	}
	item, err := readPublicRecipe(r.Context(), h.db, recipeID)
	if errors.Is(err, errRecipeDetailNotFound) || errors.Is(err, errRecipeDetailDenied) {
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	// Marshal writes "<" as \u003c. That keeps recipe text from ending the
	// script element, and from forming the "<!--{" marker that the web server
	// would run as a template. Don't switch to an encoder that leaves it as is.
	data, err := json.Marshal(schemaRecipeFrom(item, h.origin))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	_, _ = fmt.Fprintf(w, `<script type="application/ld+json">%s</script>`, data)
}

func schemaRecipeFrom(item publicRecipeDetail, origin string) schemaRecipe {
	result := schemaRecipe{
		Context: "https://schema.org", Type: "Recipe",
		Name: item.Title, Description: item.Description,
		URL:       recipePageURL(origin, item.ID),
		Published: item.CreatedAt, Modified: item.UpdatedAt,
		PrepTime: schemaMinutes(item.PrepTime), CookTime: schemaMinutes(item.CookTime),
		TotalTime:    schemaMinutes(item.PrepTime + item.CookTime),
		Keywords:     strings.Join(item.Tags, ", "),
		Ingredients:  []string{},
		Instructions: []schemaStep{},
		Measured:     item.Ingredients,
	}
	if item.CreatorName != "" {
		result.Author = schemaPerson{Type: "Person", Name: item.CreatorName}
	}
	if item.Image != "" {
		result.Image = origin + item.Image
	}
	if item.Servings > 0 {
		result.Yield = strconv.Itoa(item.Servings)
	}
	for _, part := range item.Ingredients {
		result.Ingredients = append(result.Ingredients, ingredientLine(part))
	}
	for _, step := range item.Steps {
		result.Instructions = append(result.Instructions, schemaStep{Type: "HowToStep", Text: step.Text, Minutes: step.Minutes, HandsOff: step.HandsOff})
	}
	return result
}

func ingredientLine(part ingredient) string {
	line := strings.TrimSpace(part.Quantity + " " + part.Name)
	if part.Notes != "" {
		line += ", " + part.Notes
	}
	return line
}

// schemaMinutes writes minutes the way schema.org expects, such as PT90M.
func schemaMinutes(minutes int) string {
	if minutes <= 0 {
		return ""
	}
	return fmt.Sprintf("PT%dM", minutes)
}

// readSchemaRecipe turns the schema.org form back into a recipe. It returns
// false for times or servings that schemaRecipeFrom would not have written.
func readSchemaRecipe(described schemaRecipe) (publicRecipeDetail, bool) {
	item := publicRecipeDetail{
		CreatorName: described.Author.Name, Title: described.Name, Description: described.Description,
		Ingredients: described.Measured, CreatedAt: described.Published, UpdatedAt: described.Modified,
	}
	var servingsErr, prepErr, cookErr error
	if described.Yield != "" {
		item.Servings, servingsErr = strconv.Atoi(described.Yield)
	}
	item.PrepTime, prepErr = readSchemaMinutes(described.PrepTime)
	item.CookTime, cookErr = readSchemaMinutes(described.CookTime)
	for _, step := range described.Instructions {
		item.Steps = append(item.Steps, recipeStep{Text: step.Text, Minutes: step.Minutes, HandsOff: step.HandsOff})
	}
	return item, errors.Join(servingsErr, prepErr, cookErr) == nil
}

func readSchemaMinutes(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	return strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(value, "PT"), "M"))
}

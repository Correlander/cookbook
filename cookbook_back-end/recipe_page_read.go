package main

import (
	"encoding/json"
	"html"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Many websites describe their recipes in schema.org's standard form, as JSON
// in a script element. Sites write the same thing in many ways, so this file
// brings them all to a recipeInput and says what it couldn't be sure of.

const (
	importMaxRecipes = 20
	// These stop a page that refers to itself over and over.
	importMaxDepth = 20
	importMaxParts = 2000
)

type importedRecipe struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	// Ingredients from most sites have the whole line as their name. The form
	// splits it, as it does for a pasted list.
	Ingredients []ingredient    `json:"ingredients"`
	Steps       []recipeStep    `json:"steps"`
	Servings    int             `json:"servings"`
	PrepTime    int             `json:"prep_time_minutes"`
	CookTime    int             `json:"cook_time_minutes"`
	Tags        []string        `json:"tags"`
	Author      string          `json:"author"`
	Warnings    []importWarning `json:"warnings"`
}

// importWarning is something the person should check, with the page's own words.
type importWarning struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

type schemaNode = map[string]any

type recipePage struct {
	byID    map[string]schemaNode
	recipes []schemaNode
	// mains are what the page says it is mainly about.
	mains []any
}

var (
	scriptElement = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script`)
	htmlTag       = regexp.MustCompile(`(?s)<!--.*?-->|</?[a-zA-Z][^>]*>`)
	htmlLineEnd   = regexp.MustCompile(`(?i)<br\b[^>]*>|</(?:p|li|div|h[1-6])\s*>`)
	stepNumber    = regexp.MustCompile(`(?i)^(?:step\s*\d+\s*[.:)-]?|\d+[.)])(?:\s+|$)`)
	firstNumber   = regexp.MustCompile(`\d+`)
	plainServings = regexp.MustCompile(`(?i)^(?:serves|servings?:?|yields?:?|makes)?\s*\d+\s*(?:servings?|people|persons?|portions?)?\.?$`)
	isoDuration   = regexp.MustCompile(`(?i)^P(?:([\d.]+)Y)?(?:([\d.]+)M)?(?:([\d.]+)W)?(?:([\d.]+)D)?(?:T(?:([\d.]+)H)?(?:([\d.]+)M)?(?:([\d.]+)S)?)?$`)
)

// readRecipePage returns the recipes that a web page describes. There is more
// than one only when the page doesn't say which recipe it is about.
func readRecipePage(page []byte) []importedRecipe {
	found := recipePage{byID: map[string]schemaNode{}}
	for _, script := range scriptElement.FindAllSubmatch(page, -1) {
		if !strings.Contains(strings.ToLower(html.UnescapeString(string(script[1]))), "application/ld+json") {
			continue
		}
		// One broken script must not hide the recipe in another.
		var value any
		if json.Unmarshal(script[2], &value) == nil || json.Unmarshal(escapeLineBreaks(script[2]), &value) == nil {
			found.collect(value, 0)
		}
	}
	for _, main := range found.mains {
		if node := found.resolve(main); isSchemaType(node, "Recipe") {
			if item, ok := found.read(node); ok {
				return []importedRecipe{item}
			}
		}
	}
	items := []importedRecipe{}
	for _, node := range found.recipes {
		item, ok := found.read(node)
		if !ok {
			continue
		}
		same := slices.IndexFunc(items, func(other importedRecipe) bool {
			return strings.EqualFold(item.Title, other.Title) && slices.Equal(item.Ingredients, other.Ingredients)
		})
		if same < 0 {
			items = append(items, item)
		} else if len(item.Steps) > len(items[same].Steps) {
			items[same] = item
		}
		if len(items) == importMaxRecipes {
			break
		}
	}
	return items
}

// escapeLineBreaks repairs the most common mistake in hand-made JSON: a text
// that runs over several lines.
func escapeLineBreaks(script []byte) []byte {
	repaired := make([]byte, 0, len(script))
	inText, escaped := false, false
	for _, char := range script {
		switch {
		case escaped:
			escaped = false
		case char == '\\':
			escaped = inText
		case char == '"':
			inText = !inText
		}
		switch {
		case char >= ' ' || !inText:
			repaired = append(repaired, char)
		case char == '\n':
			repaired = append(repaired, `\n`...)
		default:
			repaired = append(repaired, ' ')
		}
	}
	return repaired
}

func (p *recipePage) collect(value any, depth int) {
	if depth > importMaxDepth {
		return
	}
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			p.collect(item, depth+1)
		}
	case schemaNode:
		if id, _ := value["@id"].(string); id != "" && len(value) > len(p.byID[id]) {
			p.byID[id] = value
		}
		if isSchemaType(value, "Recipe") {
			p.recipes = append(p.recipes, value)
		} else if main := value["mainEntity"]; main != nil {
			p.mains = append(p.mains, main)
		}
		for _, key := range slices.Sorted(maps.Keys(value)) {
			p.collect(value[key], depth+1)
		}
	}
}

// resolve follows a reference to something described elsewhere on the page.
func (p *recipePage) resolve(value any) schemaNode {
	node, _ := value.(schemaNode)
	if id, _ := node["@id"].(string); len(p.byID[id]) > len(node) {
		return p.byID[id]
	}
	return node
}

// isSchemaType accepts "Recipe", "https://schema.org/Recipe" and "schema:Recipe".
func isSchemaType(node schemaNode, wanted string) bool {
	for _, name := range asList(node["@type"]) {
		name, _ := name.(string)
		if name[strings.LastIndexAny(name, "/#:")+1:] == wanted {
			return true
		}
	}
	return false
}

func asList(value any) []any {
	if value == nil {
		return nil
	}
	if list, ok := value.([]any); ok {
		return list
	}
	return []any{value}
}

// schemaText returns the first text in value, still with any HTML in it.
func schemaText(value any) string {
	for _, item := range asList(value) {
		switch item := item.(type) {
		case string:
			if strings.TrimSpace(item) != "" {
				return item
			}
		case float64:
			return strconv.FormatFloat(item, 'f', -1, 64)
		case schemaNode:
			for _, key := range []string{"@value", "text", "name"} {
				if text, _ := item[key].(string); text != "" {
					return text
				}
			}
		}
	}
	return ""
}

// plainText drops HTML and extra spaces. Some sites escape their HTML twice.
// The pages show the result as text, so what is left can't become HTML again.
func plainText(written string) string {
	written = htmlTag.ReplaceAllString(html.UnescapeString(written), " ")
	return strings.Join(strings.Fields(strings.ToValidUTF8(html.UnescapeString(written), "")), " ")
}

func plainLines(written string) []string {
	lines := []string{}
	for line := range strings.Lines(htmlLineEnd.ReplaceAllString(html.UnescapeString(written), "\n")) {
		if line = plainText(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func (p *recipePage) read(node schemaNode) (importedRecipe, bool) {
	if item, ok := readCookbookRecipe(node); ok {
		return item, true
	}
	item := importedRecipe{Ingredients: []ingredient{}, Steps: []recipeStep{}, Warnings: []importWarning{}}
	warn := func(code, detail string) {
		if len(detail) > 200 {
			detail = strings.ToValidUTF8(detail[:200], "") + "…"
		}
		item.Warnings = append(item.Warnings, importWarning{Code: code, Detail: detail})
	}
	shortened := false
	fit := func(text string, limit int) string {
		if len(text) <= limit {
			return text
		}
		shortened = true
		return strings.ToValidUTF8(text[:limit], "")
	}

	item.Title = fit(plainText(schemaText(node["name"])), 200)
	item.Description = fit(plainText(schemaText(node["description"])), 5000)
	item.Author = p.author(node["author"])
	listed := node["recipeIngredient"]
	if listed == nil {
		listed = node["ingredients"] // The standard's older name for it.
	}
	for _, entry := range asList(listed) {
		lines := []string{plainText(schemaText(entry))}
		if _, single := listed.(string); single {
			lines = plainLines(schemaText(entry))
		}
		for _, line := range lines {
			if line != "" {
				item.Ingredients = append(item.Ingredients, ingredient{Name: fit(line, 300)})
			}
		}
	}
	for _, step := range p.steps(node["recipeInstructions"]) {
		item.Steps = append(item.Steps, recipeStep{Text: fit(step, 5000)})
	}
	if len(item.Ingredients) == 0 && len(item.Steps) == 0 {
		return importedRecipe{}, false
	}
	if len(item.Ingredients) > 200 {
		item.Ingredients, shortened = item.Ingredients[:200], true
	}
	if len(item.Steps) > 200 {
		item.Steps, shortened = item.Steps[:200], true
	}
	for _, key := range []string{"recipeCategory", "recipeCuisine"} {
		item.Tags = append(item.Tags, schemaTags(node[key])...)
	}

	if len(item.Ingredients) == 0 {
		warn("no_ingredients", "")
	}
	if len(item.Steps) == 0 {
		warn("no_steps", "")
	}
	var clear bool
	if item.Servings, clear = readYield(node["recipeYield"]); !clear {
		warn("servings_unclear", plainText(schemaText(node["recipeYield"])))
	}
	if item.PrepTime, clear = readDuration(node["prepTime"]); !clear {
		warn("prep_time_unclear", plainText(schemaText(node["prepTime"])))
	}
	if item.CookTime, clear = readDuration(node["cookTime"]); !clear {
		warn("cook_time_unclear", plainText(schemaText(node["cookTime"])))
	}
	if total, _ := readDuration(node["totalTime"]); total > 0 && item.PrepTime == 0 && item.CookTime == 0 {
		warn("only_total_time", strconv.Itoa(total))
	}
	if shortened {
		warn("shortened", "")
	}
	return item.checked()
}

// checked holds the recipe to the same rules as one that is typed in.
func (item importedRecipe) checked() (importedRecipe, bool) {
	input := recipeInput{Title: item.Title, Description: item.Description, Ingredients: item.Ingredients, Steps: item.Steps, Servings: item.Servings, PrepTime: item.PrepTime, CookTime: item.CookTime, Tags: item.Tags}
	if input.validate() != nil {
		return importedRecipe{}, false
	}
	item.Tags = input.Tags
	return item, true
}

// readCookbookRecipe reads the page of another Cookbook site, which also gives
// amounts, notes and step times apart.
func readCookbookRecipe(node schemaNode) (importedRecipe, bool) {
	var described schemaRecipe
	encoded, err := json.Marshal(node)
	if err != nil || node["cookbookIngredients"] == nil || json.Unmarshal(encoded, &described) != nil {
		return importedRecipe{}, false
	}
	read, ok := readSchemaRecipe(described)
	if !ok {
		return importedRecipe{}, false
	}
	return importedRecipe{
		Title: read.Title, Description: read.Description, Ingredients: read.Ingredients, Steps: read.Steps,
		Servings: read.Servings, PrepTime: read.PrepTime, CookTime: read.CookTime,
		Tags: schemaTags(described.Keywords), Author: described.Author.Name, Warnings: []importWarning{},
	}.checked()
}

func (p *recipePage) author(value any) string {
	names := []string{}
	for _, entry := range asList(value) {
		if node := p.resolve(entry); node != nil {
			entry = node["name"]
		}
		name := plainText(schemaText(entry))
		if name != "" && !strings.Contains(name, "://") && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	// A recipe's credit holds up to 80 characters.
	for len(names) > 0 {
		if all := strings.Join(names, ", "); len([]rune(all)) <= 80 && len(all) <= maxCreatorNameBytes {
			return all
		}
		names = names[:len(names)-1]
	}
	return ""
}

// steps reads instructions that are one text, a list of texts, or steps inside
// sections, and keeps their order.
func (p *recipePage) steps(instructions any) []string {
	written, parts := []string{}, 0
	var add func(value any, depth int)
	add = func(value any, depth int) {
		if parts++; parts > importMaxParts || depth > importMaxDepth {
			return
		}
		switch value := value.(type) {
		case string:
			written = append(written, value)
		case []any:
			for _, item := range value {
				add(item, depth+1)
			}
		case schemaNode:
			node := p.resolve(value)
			inside := node["itemListElement"]
			if inside == nil {
				inside = node["item"]
			}
			if text := schemaText(node["text"]); text != "" || inside == nil {
				if text == "" {
					text = schemaText(node["name"])
				}
				written = append(written, text)
				return
			}
			first := len(written)
			add(inside, depth+1)
			if name := plainText(schemaText(node["name"])); name != "" && len(written) > first && isSchemaType(node, "HowToSection") {
				written[first] = strings.TrimSuffix(name, ":") + ": " + stepNumber.ReplaceAllString(plainText(written[first]), "")
			}
		}
	}
	add(instructions, 0)
	// Some sites put every step into one text.
	if len(written) == 1 {
		written = plainLines(written[0])
	}
	steps := []string{}
	for _, text := range written {
		if text = stepNumber.ReplaceAllString(plainText(text), ""); text != "" {
			steps = append(steps, text)
		}
	}
	return steps
}

func schemaTags(value any) []string {
	tags := []string{}
	for _, entry := range asList(value) {
		for tag := range strings.SplitSeq(schemaText(entry), ",") {
			if tag = plainText(tag); tag != "" && len(tag) <= 40 && len(tags) < 15 {
				tags = append(tags, tag)
			}
		}
	}
	return tags
}

// readYield returns how many servings a recipe makes, and whether the page says
// so plainly. "12 cookies" gives 12, but that may not be 12 servings.
func readYield(value any) (int, bool) {
	guess := 0
	for _, entry := range asList(value) {
		written := plainText(schemaText(entry))
		number, _ := strconv.Atoi(firstNumber.FindString(written))
		if number < 1 || number > 1000 {
			continue
		}
		if plainServings.MatchString(written) {
			return number, true
		}
		if guess == 0 {
			guess = number
		}
	}
	return guess, plainText(schemaText(value)) == ""
}

// readDuration returns minutes, and whether the page's time could be used. A
// time that isn't given is 0 minutes and fine.
func readDuration(value any) (int, bool) {
	written := strings.TrimSpace(schemaText(value))
	if written == "" {
		return 0, true
	}
	parts := isoDuration.FindStringSubmatch(written)
	if parts == nil {
		return 0, false
	}
	total := 0.0
	for index, minutes := range []float64{math.Inf(1), math.Inf(1), 7 * 24 * 60, 24 * 60, 60, 1, 1.0 / 60} {
		if count, _ := strconv.ParseFloat(parts[index+1], 64); count > 0 {
			total += count * minutes
		}
	}
	if total > 1440 {
		return 0, false
	}
	return int(math.Ceil(total)), true
}

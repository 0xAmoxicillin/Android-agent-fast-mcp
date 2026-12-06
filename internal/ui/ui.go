package ui

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type Element struct {
	Ref        string `json:"ref"`
	Role       string `json:"role,omitempty"`
	Package    string `json:"package,omitempty"`
	Text       string `json:"text,omitempty"`
	Desc       string `json:"desc,omitempty"`
	ResourceID string `json:"resource_id,omitempty"`
	Bounds     [4]int `json:"bounds"`
	Clickable  bool   `json:"clickable,omitempty"`
	Enabled    bool   `json:"enabled,omitempty"`
	Focused    bool   `json:"focused,omitempty"`
	Scrollable bool   `json:"scrollable,omitempty"`
	Checkable  bool   `json:"checkable,omitempty"`
	Checked    bool   `json:"checked,omitempty"`
	Selected   bool   `json:"selected,omitempty"`
}

func (e Element) Center() (int, int) {
	return (e.Bounds[0] + e.Bounds[2]) / 2, (e.Bounds[1] + e.Bounds[3]) / 2
}

type Snapshot struct {
	Generation int       `json:"generation"`
	Elements   []Element `json:"elements"`
	Truncated  bool      `json:"truncated"`
}

type Node struct {
	XMLName    xml.Name `xml:"node"`
	Class      string   `xml:"class,attr"`
	Package    string   `xml:"package,attr"`
	Text       string   `xml:"text,attr"`
	Desc       string   `xml:"content-desc,attr"`
	ResourceID string   `xml:"resource-id,attr"`
	Bounds     string   `xml:"bounds,attr"`
	Clickable  string   `xml:"clickable,attr"`
	Enabled    string   `xml:"enabled,attr"`
	Focused    string   `xml:"focused,attr"`
	Scrollable string   `xml:"scrollable,attr"`
	Checkable  string   `xml:"checkable,attr"`
	Checked    string   `xml:"checked,attr"`
	Selected   string   `xml:"selected,attr"`
	Visible    string   `xml:"visible-to-user,attr"`
	Children   []Node   `xml:"node"`
}

type Document struct {
	XMLName xml.Name `xml:"hierarchy"`
	Nodes   []Node   `xml:"node"`
}

var boundsPattern = regexp.MustCompile(`^\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]$`)

func Parse(data []byte, generation, maxElements int, includeInvisible, includeSystemUI bool) (*Snapshot, error) {
	var root Document
	if err := xml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("UI_XML_INVALID: %w", err)
	}
	elements := make([]Element, 0, 64)
	for _, node := range root.Nodes {
		walk(node, &elements, includeInvisible, includeSystemUI)
	}

	truncated := false
	if maxElements > 0 && len(elements) > maxElements {
		// Keep controls the agent can act on before purely structural
		// containers. A DFS cap otherwise lets status-bar and layout nodes
		// consume the budget before a bottom button is reached.
		prioritized := make([]Element, 0, maxElements)
		for _, element := range elements {
			if interactive(element) {
				prioritized = append(prioritized, element)
				if len(prioritized) == maxElements {
					break
				}
			}
		}
		if len(prioritized) < maxElements {
			for _, element := range elements {
				if !interactive(element) {
					prioritized = append(prioritized, element)
					if len(prioritized) == maxElements {
						break
					}
				}
			}
		}
		elements = prioritized
		truncated = true
	}
	for index := range elements {
		elements[index].Ref = fmt.Sprintf("e%d", index+1)
	}
	return &Snapshot{Generation: generation, Elements: elements, Truncated: truncated}, nil
}

func walk(node Node, elements *[]Element, includeInvisible, includeSystemUI bool) {
	bounds, hasBounds := parseBounds(node.Bounds)
	visible := attrBool(node.Visible, true)
	clickable := attrBool(node.Clickable, false)
	enabled := attrBool(node.Enabled, true)
	focused := attrBool(node.Focused, false)
	scrollable := attrBool(node.Scrollable, false)
	checkable := attrBool(node.Checkable, false)
	checked := attrBool(node.Checked, false)
	selected := attrBool(node.Selected, false)

	interesting := clickable || scrollable || focused || checkable || checked || selected ||
		node.Text != "" || node.Desc != "" || node.ResourceID != ""
	if hasBounds && (includeInvisible || visible) && interesting &&
		(includeSystemUI || node.Package != "com.android.systemui") {
		*elements = append(*elements, Element{
			Role:       role(node.Class),
			Package:    node.Package,
			Text:       node.Text,
			Desc:       node.Desc,
			ResourceID: node.ResourceID,
			Bounds:     bounds,
			Clickable:  clickable,
			Enabled:    enabled,
			Focused:    focused,
			Scrollable: scrollable,
			Checkable:  checkable,
			Checked:    checked,
			Selected:   selected,
		})
	}

	for _, child := range node.Children {
		walk(child, elements, includeInvisible, includeSystemUI)
	}
}

func interactive(element Element) bool {
	return element.Clickable || element.Scrollable || element.Focused ||
		element.Checkable || element.Checked || element.Selected ||
		element.Text != "" || element.Desc != ""
}

func parseBounds(value string) ([4]int, bool) {
	match := boundsPattern.FindStringSubmatch(value)
	if len(match) != 5 {
		return [4]int{}, false
	}
	var bounds [4]int
	for index := 0; index < 4; index++ {
		number, err := strconv.Atoi(match[index+1])
		if err != nil {
			return [4]int{}, false
		}
		bounds[index] = number
	}
	if bounds[2] <= bounds[0] || bounds[3] <= bounds[1] {
		return [4]int{}, false
	}
	return bounds, true
}

func attrBool(value string, fallback bool) bool {
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func role(class string) string {
	if class == "" {
		return ""
	}
	if index := strings.LastIndex(class, "."); index >= 0 {
		class = class[index+1:]
	}
	class = strings.TrimSuffix(class, "Layout")
	return strings.ToLower(class)
}

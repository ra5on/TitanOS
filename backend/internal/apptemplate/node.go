package apptemplate

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The web interface reads templates with the npm package "yaml" (YAML 1.2,
// core schema) and turns values into text the way JavaScript does. The
// functions here do the same with a yaml.Node; what the two could read
// differently (tags, merge keys, directives, huge numbers) is an error.

var errUnsupported = errors.New("apptemplate: the template uses YAML that TitanOS only reads in the web interface")

// maxNodes bounds a template with its aliases written out.
const maxNodes = 20000

// parse reads the one document of a compose file, aliases written out.
func parse(compose string) (*yaml.Node, error) {
	for line := range strings.SplitSeq(compose, "\n") {
		if strings.HasPrefix(line, "%") {
			return nil, errUnsupported
		}
	}
	decoder := yaml.NewDecoder(strings.NewReader(compose))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("apptemplate: %w", err)
	}
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		return nil, errors.New("apptemplate: more than one YAML document")
	}
	// Decoding finds what the nodes alone do not show: keys given twice and
	// anchors that contain themselves.
	var plain map[string]any
	if err := doc.Decode(&plain); err != nil {
		return nil, fmt.Errorf("apptemplate: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("apptemplate: not a compose file")
	}
	count := 0
	return expand(doc.Content[0], &count)
}

// expand copies a node with every alias replaced by what it stands for.
func expand(n *yaml.Node, count *int) (*yaml.Node, error) {
	if *count++; *count > maxNodes || n.Style&yaml.TaggedStyle != 0 {
		return nil, errUnsupported
	}
	if n.Kind == yaml.AliasNode {
		return expand(n.Alias, count)
	}
	out := *n
	out.Anchor, out.Content = "", nil
	for i, child := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && (child.Kind != yaml.ScalarNode || child.Tag == "!!merge") {
			return nil, errUnsupported
		}
		c, err := expand(child, count)
		if err != nil {
			return nil, err
		}
		out.Content = append(out.Content, c)
	}
	if n.Kind == yaml.ScalarNode {
		v, err := scalar(n)
		if err != nil {
			return nil, err
		}
		if v == nil {
			// The encoder writes an empty plain value as "".
			out.Tag, out.Value = "!!null", "null"
		}
	}
	return &out, nil
}

var (
	nullRE  = regexp.MustCompile(`^(?:~|[Nn]ull|NULL)?$`)
	boolRE  = regexp.MustCompile(`^(?:[Tt]rue|TRUE|[Ff]alse|FALSE)$`)
	intRE   = regexp.MustCompile(`^[-+]?[0-9]+$`)
	baseRE  = regexp.MustCompile(`^0(?:o[0-7]+|x[0-9a-fA-F]+)$`)
	floatRE = regexp.MustCompile(`^[-+]?(?:\.[0-9]+|[0-9]+(?:\.[0-9]*)?)(?:[eE][-+]?[0-9]+)?$`)
	oddRE   = regexp.MustCompile(`^(?:[-+]?\.(?:inf|Inf|INF)|\.nan|\.NaN|\.NAN)$`)
)

// scalar is the value of a scalar: nil, bool, float64 or string.
func scalar(n *yaml.Node) (any, error) {
	if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return n.Value, nil
	}
	var f float64
	var err error
	switch v := n.Value; {
	case nullRE.MatchString(v):
		return nil, nil
	case boolRE.MatchString(v):
		return strings.EqualFold(v, "true"), nil
	case oddRE.MatchString(v):
		return nil, errUnsupported
	case baseRE.MatchString(v):
		var i uint64
		i, err = strconv.ParseUint(v, 0, 53)
		f = float64(i)
	case intRE.MatchString(v), floatRE.MatchString(v):
		f, err = strconv.ParseFloat(v, 64)
		if intRE.MatchString(v) && math.Abs(f) > 1<<53 {
			err = errUnsupported
		}
	default:
		return v, nil
	}
	// Beyond these JavaScript writes numbers with an exponent.
	if err != nil || math.Abs(f) >= 1e21 || f != 0 && math.Abs(f) < 1e-6 {
		return nil, errUnsupported
	}
	return f, nil
}

// text is String(value) of JavaScript for a scalar; "" for null.
func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		if v == 0 {
			return "0"
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// value is a node as plain data: map[string]any, []any or a scalar.
func value(n *yaml.Node) any {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case yaml.MappingNode:
		m := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			m[key(n.Content[i])] = value(n.Content[i+1])
		}
		return m
	case yaml.SequenceNode:
		list := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			list = append(list, value(child))
		}
		return list
	}
	v, _ := scalar(n) // expand has refused what cannot be read
	return v
}

func key(n *yaml.Node) string {
	v, _ := scalar(n)
	return text(v)
}

// get returns the value of a key of a mapping, nil if there is none.
func get(n *yaml.Node, name string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if key(n.Content[i]) == name {
			return n.Content[i+1]
		}
	}
	return nil
}

// set replaces, adds or (with nil) removes a key of a mapping.
func set(n *yaml.Node, name string, v *yaml.Node) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if key(n.Content[i]) != name {
			continue
		}
		if v == nil {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
		} else {
			n.Content[i+1] = v
		}
		return
	}
	if v != nil {
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, v)
	}
}

// quoted is a string that stays one whatever it looks like ("yes", "22:22").
func quoted(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: s}
}

func render(root *yaml.Node) (string, error) {
	var b bytes.Buffer
	encoder := yaml.NewEncoder(&b)
	encoder.SetIndent(2)
	if err := encoder.Encode(root); err != nil {
		return "", err
	}
	if err := encoder.Close(); err != nil {
		return "", err
	}
	return b.String(), nil
}

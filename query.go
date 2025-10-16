package kansoql

import (
	"github.com/alecthomas/participle/v2"
	"github.com/alecthomas/participle/v2/lexer"
)

type Expression struct {
	Left  *Term       `@@`
	Op    string      `[ @( "AND" | "OR" )`
	Right *Expression `  @@ ]`
}

type Term struct {
	Not    bool    `[ @"NOT" ]`
	Factor *Factor `@@`
}

type Factor struct {
	LParen  string      `  @LParen`
	SubExpr *Expression `@@`
	RParen  string      `  @RParen`
	Cond    *Condition  `| @@`
}

type Condition struct {
	Field string `@Ident`
	Op    string `@Operator`
	Value *Value `@@`
}

type Value struct {
	String   *string   `  @String`
	Number   *float64  `| @Number`
	Boolean  *bool     `| @Boolean`
	Variable *string   `| @Variable`
	Array    *[]string `| @LBracket @String { @Comma @String } @RBracket`
}

var basicLexer = lexer.MustSimple([]lexer.SimpleRule{
	{"whitespace", `[ \t]+`},
	{"Boolean", `true|false`},
	{"String", `'(\\'|[^'])*'`},
	{"Number", `[-+]?(\d*\.)?\d+`},
	{"Variable", `:[a-zA-Z_]\w*`},
	{"Ident", `[a-zA-Z_]\w*`},
	{"Operator", `!=|>|<|>=|<=|=|~~|!~~|~|!~`},
	{"LParen", `\(`},
	{"RParen", `\)`},
	{"LBracket", `\[`},
	{"RBracket", `\]`},
	{"Comma", `,`},
})

func Parse(q string) (*Expression, error) {
	parser := participle.MustBuild[Expression](
		participle.Lexer(basicLexer),
		participle.Unquote("String"),
	)
	return parser.ParseString("", q)
}

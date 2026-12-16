package upstreampricing

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"sync"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"
)

const newAPITieredMode = "tiered_expr"

type newAPIExpression struct {
	program *vm.Program
	used    map[string]bool
}

var newAPIExpressions = struct {
	sync.RWMutex
	programs map[string]newAPIExpression
}{programs: make(map[string]newAPIExpression)}

// Only accept operations on numeric usage, literals, and the captured outbound
// service tier. The upstream formula has no access to request bodies or headers.
type newAPIExpressionCheck struct {
	used    map[string]bool
	invalid bool
}

func (c *newAPIExpressionCheck) Visit(node *ast.Node) {
	switch n := (*node).(type) {
	case *ast.IntegerNode:
		c.invalid = c.invalid || n.Value > 1e12
		ast.Patch(node, &ast.FloatNode{Value: float64(n.Value)})
	case *ast.FloatNode:
		c.invalid = c.invalid || math.IsInf(n.Value, 0) || n.Value > 1e12
	case *ast.IdentifierNode:
		c.used[n.Value] = true
	case *ast.StringNode, *ast.BoolNode, *ast.NilNode, *ast.ConditionalNode:
	case *ast.UnaryNode:
		c.invalid = c.invalid || (n.Operator != "+" && n.Operator != "-" && n.Operator != "!")
	case *ast.BinaryNode:
		switch n.Operator {
		case "+", "-", "*", "/", "<", "<=", ">", ">=", "==", "!=", "&&", "||":
		default:
			c.invalid = true
		}
	case *ast.CallNode:
		callee, ok := n.Callee.(*ast.IdentifierNode)
		if !ok {
			c.invalid = true
			return
		}
		switch callee.Value {
		case "param":
			if len(n.Arguments) == 1 {
				name, ok := n.Arguments[0].(*ast.StringNode)
				if ok && name.Value == "service_tier" {
					return
				}
			}
			c.invalid = true
		case "tier":
			if len(n.Arguments) == 2 {
				if _, ok := n.Arguments[0].(*ast.StringNode); ok {
					return
				}
			}
			c.invalid = true
		case "min", "max", "abs", "ceil", "floor":
		default:
			c.invalid = true
		}
	default:
		c.invalid = true
	}
}

func newAPIExpressionEnv() map[string]any {
	return map[string]any{
		"p": 0.0, "c": 0.0, "len": 0.0, "cr": 0.0, "cc": 0.0, "cc1h": 0.0, "cc12h": 0.0,
		"tier":  func(_ string, value float64) float64 { return value },
		"param": func(_ string) any { return nil },
		"min":   math.Min, "max": math.Max, "abs": math.Abs, "ceil": math.Ceil, "floor": math.Floor,
	}
}

func compileNewAPIExpression(formula string) (newAPIExpression, error) {
	if formula == "" || len(formula) > 4096 {
		return newAPIExpression{}, safeError("上游计费公式为空或超出长度限制")
	}
	newAPIExpressions.RLock()
	compiled, ok := newAPIExpressions.programs[formula]
	newAPIExpressions.RUnlock()
	if ok {
		return compiled, nil
	}
	check := &newAPIExpressionCheck{used: make(map[string]bool)}
	program, err := expr.Compile(strings.TrimPrefix(formula, "v1:"),
		expr.Env(newAPIExpressionEnv()), expr.DisableAllBuiltins(), expr.AsFloat64(),
		expr.MaxNodes(256), expr.Optimize(false), expr.Patch(check))
	if err != nil || check.invalid {
		return newAPIExpression{}, safeError("上游计费公式无效或包含尚未支持的规则")
	}
	compiled = newAPIExpression{program: program, used: check.used}
	newAPIExpressions.Lock()
	if len(newAPIExpressions.programs) >= 256 {
		clear(newAPIExpressions.programs)
	}
	newAPIExpressions.programs[formula] = compiled
	newAPIExpressions.Unlock()
	return compiled, nil
}

func (f newAPIExpression) cost(u Usage) (*big.Rat, string, error) {
	for _, n := range []int{u.Output, u.CacheRead, u.CacheWrite, u.CacheWrite5m, u.CacheWrite1h, u.CacheWrite30m, u.CacheWrite12h} {
		if n < 0 || int64(n) > math.MaxInt32 {
			return nil, "", safeError("计费公式的 Token 用量超出范围")
		}
	}
	contextTokens := float64(u.Input) + float64(u.CacheRead) + float64(u.CacheWrite)
	if contextTokens < 0 || contextTokens > math.MaxInt32 {
		return nil, "", safeError("计费公式的输入用量超出范围")
	}
	if contextTokens == 0 && u.Output == 0 {
		return nil, "", safeError("缺少上游 Token 用量")
	}
	short := u.CacheWrite
	for _, n := range []int{u.CacheWrite5m, u.CacheWrite1h, u.CacheWrite30m, u.CacheWrite12h} {
		if n > short {
			return nil, "", safeError("缓存写入用量明细不一致")
		}
		short -= n
	}
	if f.used["param"] && u.RequestServiceTier == nil {
		return nil, "", safeError("计费公式需要上游请求的服务层级")
	}
	env := newAPIExpressionEnv()
	// Unpriced caches go back into p, while len always sees the full context.
	// For long-lived writes New API uses the short write price with a TTL
	// multiplier when the expression has no dedicated price.
	prompt := float64(u.Input)
	reads := float64(u.CacheRead)
	writes := float64(short) + float64(u.CacheWrite5m) + float64(u.CacheWrite30m)
	hour, twelveHours := float64(u.CacheWrite1h), float64(u.CacheWrite12h)
	if !f.used["cr"] {
		prompt += reads
	}
	if !f.used["cc1h"] {
		writes += hour * 1.6
	}
	if !f.used["cc12h"] {
		writes += twelveHours * 2
	}
	if !f.used["cc"] {
		prompt += writes
	}
	env["p"], env["c"], env["len"] = max(prompt, 0), float64(u.Output), contextTokens
	env["cr"], env["cc"], env["cc1h"], env["cc12h"] = reads, writes, hour, twelveHours
	if u.RequestServiceTier != nil && *u.RequestServiceTier != "" {
		env["param"] = func(_ string) any { return *u.RequestServiceTier }
	}
	var tier string
	env["tier"] = func(name string, value float64) float64 {
		tier = name
		return value
	}
	out, err := expr.Run(f.program, env)
	cost, ok := out.(float64)
	if err != nil || !ok || math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
		return nil, "", safeError("上游计费公式未返回有效金额")
	}
	value, ok := new(big.Rat).SetString(strconv.FormatFloat(cost, 'g', 15, 64))
	if !ok {
		return nil, "", safeError("上游计费公式未返回有效金额")
	}
	return value.Quo(value, big.NewRat(1000000, 1)), tier, nil
}

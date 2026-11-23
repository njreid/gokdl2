package parser

import (
	"github.com/njreid/gokdl2/document"
	"github.com/njreid/gokdl2/internal/tokenizer"
	"github.com/njreid/gokdl2/relaxed"
)

type stateTransitionFunc func(*ParseContext, tokenizer.Token) error

// stateTransitions maps a given parser state to the tokens allowed in that state, and provides a transition function
// that accepts a token and a context, processes the token, and updates the parser state
//
// This map is the readable source of truth; init flattens it into dispatch for the hot path.
var stateTransitions = map[parserState]map[tokenizer.TokenID]stateTransitionFunc{
	stateDocument: {
		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			// cannot insert whitespace immediately after type annotation in v1, for... reasons
			if c.typeAnnot.Valid() && c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			return nil
		},
		tokenizer.ClassIdentifier: func(c *ParseContext, t tokenizer.Token) error {
			// an Identifier in the outermost context is always a node declaration
			var node *document.Node
			if c.ignoreNextNode {
				node = c.createNode()
				c.ignoreNextNode = false
			} else {
				node = c.addNode()
			}

			if err := c.setNodeNameToken(node, t); err != nil {
				return err
			}

			if c.comments && c.capKind == capNone {
				c.attachBefore(node, t)
			}
			if c.typeAnnot.Valid() {
				ta, err := document.TypeAnnotationFromToken(c.typeAnnot)
				if err != nil {
					return err
				}
				node.Type = ta
				node.EmptyType = ta == ""
				c.typeAnnot.Clear()
			}
			c.pushState(stateNode)
			return nil
		},
		tokenizer.ParensOpen: func(c *ParseContext, t tokenizer.Token) error {
			// a ( in the outermost context is the beginning of a type annotation for a node
			if c.comments {
				c.noteTypeStart(t)
			}
			c.pushState(stateTypeAnnot)
			return nil
		},
		tokenizer.ClassTerminator: func(c *ParseContext, t tokenizer.Token) error {
			if c.typeAnnot.Valid() {
				return expectedValueAfterType(c, t)
			}

			// ignore extraneous newlines, semicolons, and EOF
			return nil
		},
		tokenizer.ClassComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.typeAnnot.Valid() && c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			if c.comments {
				c.noteComment(t)
			}
			return nil
		},
		tokenizer.TokenComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.typeAnnot.Valid() {
				return unexpectedToken(c, t)
			}
			c.markIgnoreFromContinuation()
			c.ignoreNextNode = true
			c.slashdash = t
			if c.comments {
				c.startCapture(capNode, t)
			}
			return nil
		},
		tokenizer.Continuation: func(c *ParseContext, t tokenizer.Token) error {
			c.startContinuation()
			return nil
		},
	},
	stateChildren: {
		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			// cannot insert whitespace immediately after type annotation in v1, for... reasons
			if c.typeAnnot.Valid() && c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			return nil
		},
		tokenizer.ClassComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.typeAnnot.Valid() && c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}

			if c.comments {
				c.noteComment(t)
			}
			return nil
		},
		tokenizer.Continuation: func(c *ParseContext, t tokenizer.Token) error {
			c.startContinuation()
			return nil
		},
		tokenizer.TokenComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.typeAnnot.Valid() {
				return unexpectedToken(c, t)
			}
			c.markIgnoreFromContinuation()
			c.ignoreNextNode = true
			c.slashdash = t
			if c.comments {
				c.startCapture(capNode, t)
			}
			return nil
		},
		tokenizer.ParensOpen: func(c *ParseContext, t tokenizer.Token) error {
			// a ( inside a node declaration is the beginning of a type annotation for a node
			if c.comments {
				c.noteTypeStart(t)
			}
			c.pushState(stateTypeAnnot)
			return nil
		},
		tokenizer.Newline: func(c *ParseContext, t tokenizer.Token) error {
			// ignore extraneous newlines
			return nil
		},
		tokenizer.ClassIdentifier: func(c *ParseContext, t tokenizer.Token) error {
			// an Identifier in the child context is always a node declaration
			var node *document.Node
			if c.ignoreNextNode || c.ignoreChildren > 0 {
				node = c.createNode()
				c.ignoreNextNode = false
			} else {
				node = c.addNode()
			}
			if err := c.setNodeNameToken(node, t); err != nil {
				return err
			}

			if c.comments && c.capKind == capNone {
				c.attachBefore(node, t)
			}
			if c.typeAnnot.Valid() {
				ta, err := document.TypeAnnotationFromToken(c.typeAnnot)
				if err != nil {
					return err
				}
				node.Type = ta
				node.EmptyType = ta == ""
				c.typeAnnot.Clear()
			}
			c.pushState(stateNode)
			return nil
		},
		tokenizer.BraceClose: func(c *ParseContext, t tokenizer.Token) error {
			if c.ignoreNextNode {
				return unexpectedToken(c, t)
			}
			if c.ignoreChildren == 0 {
				c.realBlockClosed = c.currentNode()
			}
			if c.ignoreChildren > 0 {
				c.ignoreChildren--
				if c.ignoreChildren == 0 {
					c.afterIgnoredChildBlock = !c.ignoreChildBlockFromContinuation
					c.ignoreChildBlockFromContinuation = false
					if c.capKind == capBlock {
						c.endCapture(true, t)
					}
				}
			} else if c.comments && c.capKind == capNone {
				c.flushInside()
			}

			_, err := c.popState()
			return err
		},
	},

	stateTypeAnnot: {
		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			return nil
		},
		tokenizer.ClassComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			if c.comments {
				c.noteComment(t)
			}
			return nil
		},
		tokenizer.Continuation: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			c.startContinuation()
			return nil
		},
		tokenizer.BareIdentifier: func(c *ParseContext, t tokenizer.Token) error {
			c.typeAnnot = t
			c.state = stateTypeDone
			return nil
		},
		tokenizer.ClassString: func(c *ParseContext, t tokenizer.Token) error {
			// a type annotation names a type; an expression string is code, not a name
			if t.ID == tokenizer.ExpressionString {
				return unexpectedToken(c, t)
			}
			c.typeAnnot = t
			c.state = stateTypeDone
			return nil
		},
	},
	stateTypeDone: {
		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			return nil
		},
		tokenizer.ClassComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			if c.comments {
				c.noteComment(t)
			}
			return nil
		},
		tokenizer.Continuation: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			c.startContinuation()
			return nil
		},
		tokenizer.ParensClose: func(c *ParseContext, t tokenizer.Token) error {
			_, err := c.popState()
			return err
		},
	},
	stateNode: {
		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			c.state = stateNodeParams
			return nil
		},
		tokenizer.ClassTerminator: func(c *ParseContext, t tokenizer.Token) error {
			if c.continuation {
				return nil
			} else {
				_, _, err := c.popNodeAndState()
				return err
			}
		},
		tokenizer.Equals: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.RelaxedNonCompliant.Permit(relaxed.YAMLTOMLAssignments) {
				c.state = stateNodeParams
				return nil
			} else {
				return unexpectedToken(c, t)
			}
		},
		tokenizer.BraceOpen: func(c *ParseContext, t tokenizer.Token) error {
			if c.ignoreNextNode || c.ignoreChildren > 0 {
				c.ignoreChildBlockFromContinuation = c.ignoreFromContinuation
				c.ignoreFromContinuation = false
				c.ignoreNextNode = false
				c.ignoreChildren++
			}
			return c.pushChildren(t)
		},
		tokenizer.Continuation: func(c *ParseContext, t tokenizer.Token) error {
			c.startContinuation()
			return nil
		},
		tokenizer.ClassComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.comments {
				c.noteComment(t)
			}
			// a multi-line comment is whitespace (node-space) in both versions, so entries may follow it; a
			// single-line comment is a node terminator and is followed by the newline that ends the node
			if t.ID == tokenizer.MultiLineComment {
				c.state = stateNodeParams
			}
			return nil
		},
		tokenizer.BraceClose: func(c *ParseContext, t tokenizer.Token) error {
			_, _, err := c.popNodeAndState()
			if err != nil {
				return err
			}
			return ErrReenterState
		},
	},
	stateNodeParams: {
		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			// cannot insert whitespace immediately after type annotation in v1, for... reasons
			if c.typeAnnot.Valid() && c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			return nil
		},
		tokenizer.Equals: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.RelaxedNonCompliant.Permit(relaxed.YAMLTOMLAssignments) && !c.typeAnnot.Valid() && !c.ident.Valid() {
				// ignore
				return nil
			} else {
				return unexpectedToken(c, t)
			}
		},
		tokenizer.TokenComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.typeAnnot.Valid() {
				return unexpectedToken(c, t)
			}
			c.markIgnoreFromContinuation()
			c.ignoreNextArgProp = true
			if c.comments {
				c.startCapture(capArg, t)
			}
			return nil
		},
		tokenizer.ClassComment: func(c *ParseContext, t tokenizer.Token) error {
			// cannot insert comment immediately after type annotation in v1, for... reasons
			if c.typeAnnot.Valid() && c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			if c.comments {
				c.noteComment(t)
			}
			return nil
		},
		tokenizer.SingleLineComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.comments {
				c.noteComment(t)
			}
			if c.ignoreNextArgProp {
				return nil
			}
			c.state = stateNodeEnd
			return nil
		},
		tokenizer.Continuation: func(c *ParseContext, t tokenizer.Token) error {
			c.startContinuation()
			return nil
		},
		tokenizer.ParensOpen: func(c *ParseContext, t tokenizer.Token) error {
			if err := c.checkEntryAfterBlock(t); err != nil {
				return err
			}
			// a ( inside a node declaration is the beginning of a type annotation for a value; only one is allowed
			if c.typeAnnot.Valid() {
				return unexpectedToken(c, t)
			}
			c.pushState(stateTypeAnnot)
			return nil
		},
		tokenizer.BareIdentifier: func(c *ParseContext, t tokenizer.Token) error {
			if err := c.checkEntryAfterBlock(t); err != nil {
				return err
			}
			if c.opts.RelaxedNonCompliant.Permit(relaxed.NGINXSyntax) || c.opts.Version == tokenizer.VersionV2 {
				// a bare identifier inside a node declaration in nginx syntax mode or KDL v2 is either an argument or a property name; save it
				c.ident = t
				c.state = stateArgProp
			} else {
				// a bare identifier inside a KDL node declaration is a property name; save it
				c.ident = t
				c.state = stateProperty
			}

			return nil
		},
		tokenizer.BraceClose: func(c *ParseContext, t tokenizer.Token) error {
			c.endArgCapture(false, t)
			_, _, err := c.popNodeAndState()
			if err != nil {
				return err
			}
			return ErrReenterState
		},

		tokenizer.SuffixedDecimal: func(c *ParseContext, t tokenizer.Token) error {
			if err := c.checkEntryAfterBlock(t); err != nil {
				return err
			}
			// a suffixed identifier inside a node declaration can only be an argument
			c.typeAnnot.Clear()
			c.ident.Clear()

			if c.ignoreNextArgProp {
				c.ignoreNextArgProp = false
				c.endArgCapture(true, t)
			} else if err := c.addArgumentToken(c.currentNode(), t, c.typeAnnot); err != nil {
				return err
			}

			c.state = stateNodeParams
			return nil
		},
		tokenizer.ClassString: func(c *ParseContext, t tokenizer.Token) error {
			if err := c.checkEntryAfterBlock(t); err != nil {
				return err
			}
			// a string value inside a node declaration is either an argument or a property name; save it
			c.ident = t
			c.state = stateArgProp
			return nil
		},
		tokenizer.ClassNonStringValue: func(c *ParseContext, t tokenizer.Token) error {
			if err := c.checkEntryAfterBlock(t); err != nil {
				return err
			}
			// a non-string value inside a node declaration is always an argument, but we save it just to make sure it isn't followed by an equal sign
			c.ident = t
			c.state = stateArgProp
			return nil
		},
		tokenizer.BraceOpen: func(c *ParseContext, t tokenizer.Token) error {
			if c.ignoreNextArgProp || c.ignoreChildren > 0 {
				c.ignoreChildBlockFromContinuation = c.ignoreFromContinuation
				c.ignoreFromContinuation = false
				c.ignoreNextArgProp = false
				c.ignoreChildren++
				if c.capKind == capArg {
					// a slash-dashed child block, not an argument
					c.capKind = capBlock
				}
			}
			return c.pushChildren(t)
		},
		tokenizer.ClassTerminator: func(c *ParseContext, t tokenizer.Token) error {
			if c.continuation {
				return nil
			} else if c.ignoreNextArgProp {
				if t.ID == tokenizer.Newline {
					return nil
				}
				return unexpectedToken(c, t)
			} else if c.typeAnnot.Valid() {
				return expectedValueAfterType(c, t)
			} else {
				_, _, err := c.popNodeAndState()
				return err
			}
		},
	},
	stateNodeEnd: {
		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			return nil
		},
		tokenizer.ClassEndOfLine: func(c *ParseContext, t tokenizer.Token) error {
			if c.continuation {
				c.stopContinuation()
				c.state = stateNodeParams
				return nil
			} else {
				_, _, err := c.popNodeAndState()
				return err
			}
		},
	},
	stateProperty: {
		tokenizer.Equals: func(c *ParseContext, t tokenizer.Token) error {
			// cannot cannot use a type annotation on a property key
			if c.typeAnnot.Valid() {
				return unexpectedToken(c, t)
			}

			// equals is the only valid value after a bare-identifier property name
			c.state = statePropertyValue
			return nil
		},
		tokenizer.BraceClose: func(c *ParseContext, t tokenizer.Token) error {
			// a property name without '=' and a value is incomplete
			return unexpectedToken(c, t)
		},
	},
	stateArgProp: {
		tokenizer.ParensOpen: func(c *ParseContext, t tokenizer.Token) error {
			// in v2, whitespace after a value doesn't end the arg/prop decision (a '=' may follow); a '(' starts the
			// type annotation of the next value, so the pending value was an argument
			if !c.ident.Valid() {
				return unexpectedToken(c, t)
			}
			if c.ignoreNextArgProp {
				c.ignoreNextArgProp = false
				c.endArgCapture(false, t)
			} else if err := c.addArgumentToken(c.currentNode(), c.ident, c.typeAnnot); err != nil {
				return err
			}
			c.typeAnnot.Clear()
			c.ident.Clear()
			c.state = stateNodeParams
			c.pushState(stateTypeAnnot)
			return nil
		},
		tokenizer.TokenComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.ignoreNextArgProp {
				c.ignoreNextArgProp = false
				c.endArgCapture(false, t)
			} else if c.ident.Valid() {
				if err := c.addArgumentToken(c.currentNode(), c.ident, c.typeAnnot); err != nil {
					return err
				}
			}
			if c.ident.Valid() {
				c.typeAnnot.Clear()
				c.ident.Clear()
			} else if c.typeAnnot.Valid() {
				return expectedValueAfterType(c, t)
			}

			c.ignoreNextArgProp = true
			c.markIgnoreFromContinuation()
			c.state = stateNodeParams
			if c.comments {
				c.startCapture(capArg, t)
			}
			return nil
		},

		tokenizer.BraceOpen: func(c *ParseContext, t tokenizer.Token) error {
			// if we're at the end of the node and didn't find an equal sign, it was just an argument

			if c.ident.Valid() {
				if c.ignoreNextArgProp {
					c.ignoreNextArgProp = false
					c.endArgCapture(false, t)
				} else if err := c.addArgumentToken(c.currentNode(), c.ident, c.typeAnnot); err != nil {
					return err
				}
				c.typeAnnot.Clear()
				c.ident.Clear()
			}

			if c.ignoreNextArgProp || c.ignoreChildren > 0 {
				c.ignoreNextArgProp = false
				c.ignoreChildren++
			}

			return c.pushChildren(t)
		},
		tokenizer.Equals: func(c *ParseContext, t tokenizer.Token) error {
			// cannot cannot use a type annotation on a property key
			// cannot use anything but an identifier or string as a property name
			if c.typeAnnot.Valid() || (c.ident.ID != tokenizer.BareIdentifier && c.ident.ID != tokenizer.QuotedString && c.ident.ID != tokenizer.RawString) {
				return unexpectedToken(c, t)
			}

			// equals indicates that it's a property
			if c.comments {
				c.mergeInline()
			}
			c.state = statePropertyValue
			return nil
		},

		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version == tokenizer.VersionV2 {
				return nil
			}

			// whitespace indicates it was definitely an arg, not a prop
			if c.ignoreNextArgProp {
				c.ignoreNextArgProp = false
				c.endArgCapture(false, t)
			} else if err := c.addArgumentToken(c.currentNode(), c.ident, c.typeAnnot); err != nil {
				return err
			}
			c.typeAnnot.Clear()
			c.ident.Clear()

			c.state = stateNodeParams
			return nil
		},

		tokenizer.ClassComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version == tokenizer.VersionV2 {
				if c.comments {
					c.noteComment(t)
				}
				return nil
			}
			// in v1 a comment directly after a value ends the argument, as whitespace does; the comment itself is then
			// handled by stateNodeParams (a single-line comment also ends the node there)
			if c.ignoreNextArgProp {
				c.ignoreNextArgProp = false
				c.endArgCapture(false, t)
			} else if err := c.addArgumentToken(c.currentNode(), c.ident, c.typeAnnot); err != nil {
				return err
			}
			c.typeAnnot.Clear()
			c.ident.Clear()
			c.state = stateNodeParams
			return ErrReenterState
		},

		tokenizer.Continuation: func(c *ParseContext, t tokenizer.Token) error {
			c.startContinuation()
			return nil
		},

		tokenizer.ClassTerminator: func(c *ParseContext, t tokenizer.Token) error {
			if c.continuation {
				return nil
			}
			if c.ident.Valid() {
				// if we're at the end of the node and have an identifier but didn't find an equal sign, it was just an argument
				if c.ignoreNextArgProp {
					c.ignoreNextArgProp = false
					c.endArgCapture(false, t)
				} else if err := c.addArgumentToken(c.currentNode(), c.ident, c.typeAnnot); err != nil {
					return err
				}
				c.typeAnnot.Clear()
				c.ident.Clear()
			}

			// and the node is done
			_, _, err := c.popNodeAndState()
			return err
		},
		tokenizer.ClassValue: func(c *ParseContext, t tokenizer.Token) error {
			// if we found a value, but we already have an identifier queued, it was an argument, so save it
			if c.ignoreNextArgProp {
				c.ignoreNextArgProp = false
				c.endArgCapture(false, t)
			} else if err := c.addArgumentToken(c.currentNode(), c.ident, c.typeAnnot); err != nil {
				return err
			}
			c.typeAnnot.Clear()
			c.ident.Clear()

			c.ident = t
			// c.state stays the same, because we're still determining if this is an arg or prop
			return nil
		},
		tokenizer.BraceClose: func(c *ParseContext, t tokenizer.Token) error {
			if c.ident.Valid() {
				// if we're at the end of the node and have an identifier but didn't find an equal sign, it was just an argument
				if c.ignoreNextArgProp {
					c.ignoreNextArgProp = false
					c.endArgCapture(false, t)
				} else if err := c.addArgumentToken(c.currentNode(), c.ident, c.typeAnnot); err != nil {
					return err
				}
				c.typeAnnot.Clear()
				c.ident.Clear()
			}

			_, _, err := c.popNodeAndState()
			if err != nil {
				return err
			}
			return ErrReenterState
		},
	},
	statePropertyValue: {
		tokenizer.Whitespace: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			return nil
		},
		tokenizer.ClassComment: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			if c.comments {
				c.noteComment(t)
			}
			return nil
		},
		tokenizer.Continuation: func(c *ParseContext, t tokenizer.Token) error {
			if c.opts.Version != tokenizer.VersionV2 {
				return unexpectedToken(c, t)
			}
			c.startContinuation()
			return nil
		},
		tokenizer.ParensOpen: func(c *ParseContext, t tokenizer.Token) error {
			// a ( inside a node declaration is hte beginning of a type annotation for a node
			c.pushState(stateTypeAnnot)
			return nil
		},
		tokenizer.ClassValue: func(c *ParseContext, t tokenizer.Token) error {
			// KDL v1 values are strings, numbers, booleans and null; a bare identifier is only a value in v2 or in
			// relaxed NGINX mode
			if t.ID == tokenizer.BareIdentifier && c.opts.Version != tokenizer.VersionV2 &&
				!c.opts.RelaxedNonCompliant.Permit(relaxed.NGINXSyntax) {
				return unexpectedToken(c, t)
			}
			if c.ignoreNextArgProp {
				c.ignoreNextArgProp = false
				c.endArgCapture(true, t)
			} else if _, err := c.addPropertyToken(c.currentNode(), c.ident, t, c.typeAnnot); err != nil {
				return err
			}
			c.typeAnnot.Clear()
			c.ident.Clear()
			c.state = stateNode
			return nil
		},
		tokenizer.BraceClose: func(c *ParseContext, t tokenizer.Token) error {
			// a property name with '=' but no value is incomplete
			return unexpectedToken(c, t)
		},
	},
}

// dispatch is stateTransitions flattened into a dense table indexed by [state][token ID], with token classes
// pre-resolved into each concrete token ID. A nil entry means the token is unexpected in that state.
var dispatch [numStates][tokenizer.NumTokenIDs]stateTransitionFunc

func init() {
	for state, handlers := range stateTransitions {
		for id := 0; id < tokenizer.NumTokenIDs; id++ {
			tid := tokenizer.TokenID(id)
			// an exact ID handler wins; otherwise the first class (in Classes order) that has a handler
			if h, ok := handlers[tid]; ok {
				dispatch[state][id] = h
				continue
			}
			for _, class := range tid.Classes() {
				if h, ok := handlers[class]; ok {
					dispatch[state][id] = h
					break
				}
			}
		}
	}
}

// lookupTransition returns the handler for a token ID in a state, or nil if out of range or unhandled.
func lookupTransition(state parserState, id tokenizer.TokenID) stateTransitionFunc {
	if uint(state) >= uint(numStates) || uint(id) >= uint(tokenizer.NumTokenIDs) {
		return nil
	}
	return dispatch[state][id]
}

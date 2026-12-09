// api/rules/errors.go
//
// RuleError carries a code, a reason and an HTTP status (403 not your turn,
// 422 tile not in your hand, and so on).

package rules

// RuleError is when a move gets rejected. Code and Reason go straight into the
// api error json, Status is the http status to send
type RuleError struct {
	Status  int
	Code    string
	Reason  string
	Message string
}

// Error lets a RuleError be used as a normal go error
func (e *RuleError) Error() string { return e.Message }

var (
	ErrGameOver    = &RuleError{409, "GAME_OVER", "", "This game has already ended."}
	ErrNotAPlayer  = &RuleError{403, "NOT_A_PLAYER", "", "You're not a player in this game."}
	ErrNotYourTurn = &RuleError{403, "NOT_YOUR_TURN", "", "It's not your turn yet."}
	ErrBadSide     = &RuleError{400, "VALIDATION_ERROR", "", "Side must be left or right."}

	ErrTileNotInHand    = &RuleError{422, "ILLEGAL_MOVE", "TILE_NOT_IN_HAND", "That tile isn't in your hand."}
	ErrTileDoesNotMatch = &RuleError{422, "ILLEGAL_MOVE", "TILE_DOES_NOT_MATCH", "That tile doesn't match the end you picked."}
	ErrWrongOpeningTile = &RuleError{422, "ILLEGAL_MOVE", "WRONG_OPENING_TILE", "You have to open with your highest double (or heaviest tile)."}

	ErrHasPlayableTile = &RuleError{422, "HAS_PLAYABLE_TILE", "", "You have a tile you can play."}
	ErrBoneyardEmpty   = &RuleError{422, "BONEYARD_EMPTY", "", "The boneyard is empty, so you'll have to pass."}
	ErrMustDraw        = &RuleError{422, "MUST_DRAW", "", "You can't pass while there are tiles left to draw."}
)

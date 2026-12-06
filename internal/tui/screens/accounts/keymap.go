package accounts

import "charm.land/bubbles/v2/key"

// KeyMap defines the keyboard shortcuts of the accounts screen.
type KeyMap struct {
	Up        key.Binding
	Down      key.Binding
	Open      key.Binding
	Back      key.Binding
	Add       key.Binding
	Edit      key.Binding
	Archive   key.Binding
	Reconcile key.Binding
	Price     key.Binding
	Switch    key.Binding
	Tick      key.Binding

	// Investing keys of the account detail; OpEdit and OpDelete apply in the operations list.
	Security key.Binding
	Op       key.Binding
	Ops      key.Binding
	OpEdit   key.Binding
	OpDelete key.Binding
}

// DefaultKeyMap returns the canonical key bindings for accounts.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Up:        key.NewBinding(key.WithKeys("k", "up"), key.WithHelp("k/↑", "up")),
		Down:      key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/↓", "down")),
		Open:      key.NewBinding(key.WithKeys("e", "enter"), key.WithHelp("e/enter", "movements")),
		Back:      key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		Add:       key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add")),
		Edit:      key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "edit")),
		Archive:   key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "archive")),
		Reconcile: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reconcile")),
		Price:     key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "set price")),
		Switch:    key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "switch section")),
		Tick:      key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "tick (reconcile)")),
		Security:  key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "add security")),
		Op:        key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "add operation")),
		Ops:       key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "operations")),
		OpEdit:    key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit operation")),
		OpDelete:  key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete operation")),
	}
}

// Bindings returns all keys as a slice for help generation and collision checks.
func (k KeyMap) Bindings() []key.Binding {
	return append(k.base(), k.investing()...)
}

func (k KeyMap) base() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Open, k.Back, k.Add, k.Edit, k.Archive, k.Reconcile, k.Switch, k.Tick}
}

// investing lists the bindings that need the investing use cases (price entry included).
func (k KeyMap) investing() []key.Binding {
	return []key.Binding{k.Price, k.Security, k.Op, k.Ops, k.OpEdit, k.OpDelete}
}

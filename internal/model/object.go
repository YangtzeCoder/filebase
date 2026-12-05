package model

// Entry is one named field in an OrderedObject.
type Entry struct {
	Key   string
	Value Value
}

// OrderedObject keeps entries in insertion order and uses positions for lookup.
type OrderedObject struct {
	entries   []Entry
	positions map[string]int
}

// NewOrderedObject creates an empty ordered object.
func NewOrderedObject() *OrderedObject {
	return &OrderedObject{}
}

// Len returns the number of fields.
func (o *OrderedObject) Len() int {
	return len(o.entries)
}

// Get returns a field value and whether the key exists.
func (o *OrderedObject) Get(key string) (Value, bool) {
	if o == nil {
		return Value{}, false
	}
	i, ok := o.positions[key]
	if !ok {
		return Value{}, false
	}
	return o.entries[i].Value, true
}

// Set replaces a field in place or appends a new field.
func (o *OrderedObject) Set(key string, value Value) {
	if o.positions == nil {
		o.positions = make(map[string]int)
	}
	if i, ok := o.positions[key]; ok {
		o.entries[i].Value = value
		return
	}
	o.positions[key] = len(o.entries)
	o.entries = append(o.entries, Entry{Key: key, Value: value})
}

// Delete removes a field and returns its previous value, if present.
func (o *OrderedObject) Delete(key string) (Value, bool) {
	if o == nil {
		return Value{}, false
	}
	i, ok := o.positions[key]
	if !ok {
		return Value{}, false
	}
	value := o.entries[i].Value
	o.removeAt(i)
	return value, true
}

func (o *OrderedObject) removeAt(i int) {
	key := o.entries[i].Key
	copy(o.entries[i:], o.entries[i+1:])
	o.entries = o.entries[:len(o.entries)-1]
	delete(o.positions, key)
	for position := i; position < len(o.entries); position++ {
		o.positions[o.entries[position].Key] = position
	}
}

// RenameKey renames a field without changing its position.
func (o *OrderedObject) RenameKey(from, to string) error {
	if o == nil {
		return ErrPathNotFound
	}
	i, ok := o.positions[from]
	if !ok {
		return ErrPathNotFound
	}
	if from == to {
		return nil
	}
	if _, exists := o.positions[to]; exists {
		return ErrPathConflict
	}
	o.entries[i].Key = to
	delete(o.positions, from)
	o.positions[to] = i
	return nil
}

// Keys returns field names in insertion order.
func (o *OrderedObject) Keys() []string {
	keys := make([]string, len(o.entries))
	for i, entry := range o.entries {
		keys[i] = entry.Key
	}
	return keys
}

// Entries returns a shallow copy of the fields in insertion order.
func (o *OrderedObject) Entries() []Entry {
	return append([]Entry(nil), o.entries...)
}

// Clone returns a deep copy of the object.
func (o *OrderedObject) Clone() *OrderedObject {
	cloned := NewOrderedObject()
	if o == nil {
		return cloned
	}
	for _, entry := range o.entries {
		cloned.Set(entry.Key, entry.Value.Clone())
	}
	return cloned
}

// Equal compares keys and values without treating insertion order as significant.
func (o *OrderedObject) Equal(other *OrderedObject) bool {
	if o == nil || other == nil {
		return o == nil && other == nil
	}
	if o.Len() != other.Len() {
		return false
	}
	for _, entry := range o.entries {
		value, ok := other.Get(entry.Key)
		if !ok || !entry.Value.Equal(value) {
			return false
		}
	}
	return true
}

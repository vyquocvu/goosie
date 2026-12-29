package dom

type PropertyDefinition struct {
	Name         string
	Syntax       string
	Inherits     bool
	InitialValue string
}

func (d *Document) RegisterProperty(def PropertyDefinition) bool {
	d.propertiesMu.Lock()
	defer d.propertiesMu.Unlock()
	if d.properties == nil {
		d.properties = make(map[string]PropertyDefinition)
	}
	if _, exists := d.properties[def.Name]; exists {
		return false
	}
	d.properties[def.Name] = def
	return true
}

func (d *Document) GetProperty(name string) (PropertyDefinition, bool) {
	d.propertiesMu.RLock()
	defer d.propertiesMu.RUnlock()
	if d.properties == nil {
		return PropertyDefinition{}, false
	}
	def, ok := d.properties[name]
	return def, ok
}

func (d *Document) RegisteredProperties() map[string]PropertyDefinition {
	d.propertiesMu.RLock()
	defer d.propertiesMu.RUnlock()
	if len(d.properties) == 0 {
		return nil
	}
	out := make(map[string]PropertyDefinition, len(d.properties))
	for k, v := range d.properties {
		out[k] = v
	}
	return out
}

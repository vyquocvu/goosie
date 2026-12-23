package ax

type Role uint8

const (
	RoleDocument Role = iota
	RoleGroup
	RoleStaticText
	RoleLink
	RoleButton
	RoleImage
	RoleTextField
	RoleSearch
	RoleProgressBar
	RoleMeter
	RoleTabGroup
	RoleTab
	RoleComboBox
	RoleOption
	RoleHeading
	RoleListBox
	RoleNavigation
	RoleMain
	RoleBanner
	RoleContentInfo
	RoleForm
	RoleRegion
	RoleArticle
	RoleComplementary
	RoleList
	RoleListItem
	RoleTable
	RoleRow
	RoleCell
	RoleColumnHeader
	RoleRowHeader
	RoleRowGroup
	RoleCaption
	RoleTabPanel
	RoleMenu
	RoleMenuBar
	RoleMenuItem
	RoleDialog
	RoleAlertDialog
	RoleAlert
	RoleSlider
	RoleSpinButton
	RoleSearchBox
	RoleCheckBox
	RoleRadio
	RoleRadioGroup
	RoleSwitch
	RoleTree
	RoleTreeItem
	RoleSeparator
	RoleGrid
	RoleGridCell
	RoleTreeGrid
	RoleFigure
	RoleDate
	RoleTime
	RoleDateTime
	RoleColorWell
	RoleSectionHeader
)

func (r Role) String() string {
	switch r {
	case RoleDocument:
		return "document"
	case RoleGroup:
		return "group"
	case RoleStaticText:
		return "text"
	case RoleLink:
		return "link"
	case RoleButton:
		return "button"
	case RoleImage:
		return "image"
	case RoleTextField:
		return "textbox"
	case RoleSearch:
		return "search"
	case RoleProgressBar:
		return "progressbar"
	case RoleMeter:
		return "meter"
	case RoleTabGroup:
		return "tablist"
	case RoleTab:
		return "tab"
	case RoleComboBox:
		return "combobox"
	case RoleOption:
		return "option"
	case RoleHeading:
		return "heading"
	case RoleListBox:
		return "listbox"
	case RoleNavigation:
		return "navigation"
	case RoleMain:
		return "main"
	case RoleBanner:
		return "banner"
	case RoleContentInfo:
		return "contentinfo"
	case RoleForm:
		return "form"
	case RoleRegion:
		return "region"
	case RoleArticle:
		return "article"
	case RoleComplementary:
		return "complementary"
	case RoleList:
		return "list"
	case RoleListItem:
		return "listitem"
	case RoleTable:
		return "table"
	case RoleRow:
		return "row"
	case RoleCell:
		return "cell"
	case RoleColumnHeader:
		return "columnheader"
	case RoleRowHeader:
		return "rowheader"
	case RoleRowGroup:
		return "rowgroup"
	case RoleCaption:
		return "caption"
	case RoleTabPanel:
		return "tabpanel"
	case RoleMenu:
		return "menu"
	case RoleMenuBar:
		return "menubar"
	case RoleMenuItem:
		return "menuitem"
	case RoleDialog:
		return "dialog"
	case RoleAlertDialog:
		return "alertdialog"
	case RoleAlert:
		return "alert"
	case RoleSlider:
		return "slider"
	case RoleSpinButton:
		return "spinbutton"
	case RoleSearchBox:
		return "searchbox"
	case RoleCheckBox:
		return "checkbox"
	case RoleRadio:
		return "radio"
	case RoleRadioGroup:
		return "radiogroup"
	case RoleSwitch:
		return "switch"
	case RoleTree:
		return "tree"
	case RoleTreeItem:
		return "treeitem"
	case RoleSeparator:
		return "separator"
	case RoleGrid:
		return "grid"
	case RoleGridCell:
		return "gridcell"
	case RoleTreeGrid:
		return "treegrid"
	case RoleFigure:
		return "figure"
	case RoleDate:
		return "Date"
	case RoleTime:
		return "InputTime"
	case RoleDateTime:
		return "DateTime"
	case RoleColorWell:
		return "ColorWell"
	case RoleSectionHeader:
		return "sectionheader"
	default:
		return "generic"
	}
}

type Prop struct {
	Name  string
	Value string
	Ref   uint64
}

func BoolProp(name string, v bool) Prop {
	if v {
		return Prop{Name: name, Value: "true"}
	}
	return Prop{Name: name, Value: "false"}
}

func StringProp(name, value string) Prop {
	return Prop{Name: name, Value: value}
}

func RefProp(name string, target uint64) Prop {
	return Prop{Name: name, Ref: target}
}

type Node struct {
	Role       Role
	RoleName   string
	DOMNodeID  uint64
	ID         string
	Label      string
	Value      string
	Href       string
	Selected   bool
	Disabled   bool
	AddressBar bool
	Focused    bool
	Level      int
	Props      []Prop

	X0, Y0, X1, Y1 float32

	Children []Node
}

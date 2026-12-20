package js

import (
	"strings"
)

func validDOMAttributeLocalName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r == 0 || r == '/' || r == '>' || r == '=' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			return false
		}
	}
	return true
}

func validDOMDoctypeName(name string) bool {
	for _, r := range name {
		if r == 0 || r == '>' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			return false
		}
	}
	return true
}

func validateDOMAttributeQName(namespace, qualifiedName string) (prefix, localName, exception string) {
	localName = qualifiedName
	if colon := strings.IndexByte(qualifiedName, ':'); colon >= 0 {
		prefix = qualifiedName[:colon]
		localName = qualifiedName[colon+1:]
		if !validDOMNamespacePrefix(prefix) {
			return prefix, localName, "InvalidCharacterError"
		}
	}
	if !validDOMAttributeLocalName(localName) {
		return prefix, localName, "InvalidCharacterError"
	}
	if prefix != "" && namespace == "" {
		return prefix, localName, "NamespaceError"
	}
	if prefix == "xml" && namespace != "http://www.w3.org/XML/1998/namespace" {
		return prefix, localName, "NamespaceError"
	}
	const xmlnsNamespace = "http://www.w3.org/2000/xmlns/"
	if (qualifiedName == "xmlns" || prefix == "xmlns") && namespace != xmlnsNamespace {
		return prefix, localName, "NamespaceError"
	}
	if namespace == xmlnsNamespace && qualifiedName != "xmlns" && prefix != "xmlns" {
		return prefix, localName, "NamespaceError"
	}
	return prefix, localName, ""
}

func (r *Runtime) requireElementLocalName(name string, method string) {
	if !validDOMElementLocalName(name) {
		panic(r.domError("InvalidCharacterError", "Failed to execute '"+method+"': the name is not a valid element local name"))
	}
}

func (r *Runtime) requireAttributeLocalName(name string, method string) {
	if !validDOMAttributeLocalName(name) {
		panic(r.domError("InvalidCharacterError", "Failed to execute '"+method+"': the name is not a valid attribute local name"))
	}
}

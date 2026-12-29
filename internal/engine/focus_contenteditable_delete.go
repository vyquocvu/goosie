package engine

import (
	"strconv"

	"github.com/vyquocvu/goosie/internal/dom"
)

func (s *Session) moveContentEditableCaret(action EditAction) {
	s.opMu.Lock()
	rt := s.jsRT
	host := s.focus
	focused := dom.IsContentEditable(host)
	s.opMu.Unlock()
	if rt == nil || !focused {
		return
	}
	direction := "right"
	switch action {
	case EditLeft:
		direction = "left"
	case EditHome:
		direction = "home"
	case EditEnd:
		direction = "end"
	}
	_ = rt.MoveSelectionCaret(host, direction)
}

func (s *Session) deleteContentEditable(forward bool) bool {
	return s.deleteContentEditableWithDeletionMode(forward, false, false)
}

func (s *Session) deleteContentEditableByWord(forward bool) bool {
	return s.deleteContentEditableWithDeletionMode(forward, true, false)
}

func (s *Session) deleteContentEditableSoftLineForward() bool {
	return s.deleteContentEditableWithDeletionMode(true, false, true)
}

func (s *Session) deleteContentEditableWithDeletionMode(forward, byWord, softLine bool) bool {
	s.opMu.Lock()
	rt := s.jsRT
	host := s.focus
	focused := dom.IsContentEditable(host)
	s.opMu.Unlock()
	if rt == nil || !focused {
		return false
	}
	inputType := "deleteContentBackward"
	if forward {
		inputType = "deleteContentForward"
	}
	if softLine && forward {
		inputType = "deleteSoftLineForward"
	}
	deleteWord := false
	if byWord {
		collapsed, err := rt.Evaluate(`(function(){var selection=getSelection();return !selection||selection.isCollapsed?"true":"false"})()`)
		deleteWord = err == nil && collapsed == "true"
		if deleteWord && forward {
			inputType = "deleteWordForward"
		} else if deleteWord {
			inputType = "deleteWordBackward"
		}
	}
	if !forward {
		atRenderedStart, boundaryErr := rt.Evaluate(`(function(){
			var selection=getSelection();if(!selection||!selection.isCollapsed)return false;
			var node=selection.anchorNode,offset=selection.anchorOffset;
			if(!node||node.nodeType!==3||offset<0||offset>node.data.length)return false;
			if(offset===0)return false;
			if(!/^[\t\n\f\r ]*$/.test(node.data.slice(0,offset)))return false;
			if(offset===node.data.length||/^[\t\n\f\r ]/.test(node.data.slice(offset)))return false;
			var whiteSpace="normal";try{whiteSpace=String(getComputedStyle(node.parentNode).whiteSpace||"normal").toLowerCase()}catch(_){}
			if(/^(pre|pre-wrap|break-spaces)$/.test(whiteSpace)||String(node.parentNode.localName||"").toLowerCase()==="pre")return false;
			var host=document.activeElement;if(!host||!host.isContentEditable)return false;
			var prefix=document.createRange();prefix.setStart(host,0);prefix.setEnd(node,offset);
			var prefixText=prefix.toString();return prefixText===node.data.slice(0,offset)&&/^[\t\n\f\r ]+$/.test(prefixText)?"true":"false";
		})()`)
		if boundaryErr == nil && atRenderedStart == "true" {
			removed, removeErr := rt.EvaluateUserInput(`(function(){var selection=getSelection(),node=selection&&selection.anchorNode,offset=selection&&selection.anchorOffset;if(!node||node.nodeType!==3||offset<=0||offset>node.data.length||!/^[\t\n\f\r ]+$/.test(node.data.slice(0,offset)))return false;node.data=node.data.slice(offset);selection.collapse(node,0);return true})()`, inputType)
			return removeErr == nil && removed == "true"
		}
	}
	if !rt.DispatchTrustedInputEvent(host, nil, inputType) {
		return false
	}
	if !forward && !deleteWord {
		captionPlaceholder, captionErr := rt.Evaluate(`(function(){var sel=getSelection();if(!sel||!sel.isCollapsed)return false;var caption=sel.anchorNode;if(!caption||caption.nodeType!==1||String(caption.localName||"").toLowerCase()!=="caption"||sel.anchorOffset!==0)return false;var hasBreak=false;for(var child=caption.firstChild;child;child=child.nextSibling){if(child.nodeType===3){if(child.data.trim())return false;continue}if(child.nodeType!==1)return false;if(String(child.localName||"").toLowerCase()==="br"){hasBreak=true;continue}if(child.textContent)return false}return hasBreak})()`)
		if captionErr == nil && captionPlaceholder == "true" {
			return false
		}
	}
	if !deleteWord && !softLine {
		definitionListRootJoinScript := `(function(){
			var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;if(!node||node.nodeType!==3)return false;
			var firstText=function(root){if(root.nodeType===3)return root;for(var child=root.firstChild;child;child=child.nextSibling){var found=firstText(child);if(found)return found}return null};
			var lastText=function(root){if(root.nodeType===3)return root;for(var child=root.lastChild;child;child=child.previousSibling){var found=lastText(child);if(found)return found}return null};
			var item=node.parentNode;while(item&&item!==host&&!/^(li|dt|dd)$/i.test(String(item.localName||"")))item=item.parentNode;if(!item||item===host||!item.parentNode)return false;
			var list=item.parentNode,listName=String(list.localName||"").toLowerCase(),sourceItem,destinationItem,sourceList,destinationList;
			if(` + strconv.FormatBool(forward) + `){
				if(String(item.localName||"").toLowerCase()!=="li"||(listName!=="ul"&&listName!=="ol")||lastText(item)!==node||offset!==node.data.length)return false;
				destinationItem=item;destinationList=list;sourceList=list.nextSibling;while(sourceList&&sourceList.nodeType===3&&!sourceList.data.trim())sourceList=sourceList.nextSibling;
				if(!sourceList||String(sourceList.localName||"").toLowerCase()!=="dl")return false;sourceItem=sourceList.firstElementChild;
			}else{
				if(!/^(dt|dd)$/i.test(String(item.localName||""))||listName!=="dl"||list.firstElementChild!==item||firstText(item)!==node||offset!==0)return false;
				sourceItem=item;sourceList=list;destinationList=list.previousSibling;while(destinationList&&destinationList.nodeType===3&&!destinationList.data.trim())destinationList=destinationList.previousSibling;
				if(!destinationList||!(/^(ul|ol)$/i.test(String(destinationList.localName||""))))return false;destinationItem=destinationList.lastElementChild;
			}
			if(!sourceItem||!destinationItem||!/^(dt|dd)$/i.test(String(sourceItem.localName||""))||String(destinationItem.localName||"").toLowerCase()!=="li"||sourceItem.isContentEditable===false||destinationItem.isContentEditable===false)return false;
			var textNode=lastText(destinationItem);if(!textNode)return false;
			var preserve=function(el){try{return /^(pre|pre-wrap|break-spaces)$/.test(String(getComputedStyle(el).whiteSpace||"normal").toLowerCase())}catch(_){return String(el.localName||"").toLowerCase()==="pre"}};
			var sourceText=firstText(sourceItem);if(!sourceText)return false;
			if(!preserve(sourceItem)&&!preserve(destinationItem)){textNode.data=textNode.data.replace(/[\t\n\f\r ]+$/g,"");sourceText.data=sourceText.data.replace(/^[\t\n\f\r ]+/,"")}
			while(sourceItem.firstChild){var child=sourceItem.firstChild,tail=destinationItem.lastChild;if(tail&&tail.nodeType===3&&child.nodeType===3){tail.data+=child.data;sourceItem.removeChild(child)}else destinationItem.appendChild(child)}
			sourceList.removeChild(sourceItem);var hasDefinition=false;for(var remaining=sourceList.firstElementChild;remaining;remaining=remaining.nextElementSibling)if(/^(dt|dd)$/i.test(String(remaining.localName||""))){hasDefinition=true;break}if(!hasDefinition&&sourceList.parentNode)sourceList.parentNode.removeChild(sourceList);
			var caretText=lastText(destinationItem),range=document.createRange();if(caretText){range.setStart(caretText,caretText.data.length);range.collapse(true);sel.removeAllRanges();sel.addRange(range)}else sel.collapse(destinationItem,destinationItem.childNodes.length);return true
		})()`
		if joined, joinErr := rt.EvaluateUserInput(definitionListRootJoinScript, inputType); joinErr == nil && joined == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		definitionListToListJoinScript := `(function(){
			var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;if(!node||node.nodeType!==3)return false;
			var firstText=function(root){if(root.nodeType===3)return root;for(var child=root.firstChild;child;child=child.nextSibling){var found=firstText(child);if(found)return found}return null};
			var lastText=function(root){if(root.nodeType===3)return root;for(var child=root.lastChild;child;child=child.previousSibling){var found=lastText(child);if(found)return found}return null};
			var item=node.parentNode;while(item&&item!==host&&!/^(li|dt|dd)$/i.test(String(item.localName||"")))item=item.parentNode;if(!item||item===host||!item.parentNode)return false;
			var list=item.parentNode,listName=String(list.localName||"").toLowerCase(),definitionItem,listItem,definitionList,otherList;
			if(` + strconv.FormatBool(forward) + `){
				if(!/^(dt|dd)$/i.test(String(item.localName||""))||listName!=="dl"||list.lastElementChild!==item||lastText(item)!==node||offset!==node.data.length)return false;
				definitionItem=item;definitionList=list;otherList=list.nextSibling;while(otherList&&otherList.nodeType===3&&!otherList.data.trim())otherList=otherList.nextSibling;
				if(!otherList||!/^(ul|ol)$/i.test(String(otherList.localName||"")))return false;listItem=otherList.firstElementChild;
			}else{
				if(String(item.localName||"").toLowerCase()!=="li"||(listName!=="ul"&&listName!=="ol")||list.firstElementChild!==item||firstText(item)!==node||offset!==0)return false;
				listItem=item;otherList=list;definitionList=list.previousSibling;while(definitionList&&definitionList.nodeType===3&&!definitionList.data.trim())definitionList=definitionList.previousSibling;
				if(!definitionList||String(definitionList.localName||"").toLowerCase()!=="dl")return false;definitionItem=definitionList.lastElementChild;
			}
			if(!listItem||String(listItem.localName||"").toLowerCase()!=="li"||!definitionItem||!/^(dt|dd)$/i.test(String(definitionItem.localName||""))||listItem.isContentEditable===false||definitionItem.isContentEditable===false)return false;
			var destinationText=lastText(definitionItem),sourceText=firstText(listItem);if(!destinationText||!sourceText)return false;
			var preserve=function(el){try{return /^(pre|pre-wrap|break-spaces)$/.test(String(getComputedStyle(el).whiteSpace||"normal").toLowerCase())}catch(_){return String(el.localName||"").toLowerCase()==="pre"}};
			if(!preserve(definitionItem)&&!preserve(listItem)){destinationText.data=destinationText.data.replace(/[\t\n\f\r ]+$/g,"");sourceText.data=sourceText.data.replace(/^[\t\n\f\r ]+/,"")}
			while(listItem.firstChild){var child=listItem.firstChild,tail=definitionItem.lastChild;if(tail&&tail.nodeType===3&&child.nodeType===3){tail.data+=child.data;listItem.removeChild(child)}else definitionItem.appendChild(child)}
			otherList.removeChild(listItem);var hasListItem=false;for(var remaining=otherList.firstElementChild;remaining;remaining=remaining.nextElementSibling)if(String(remaining.localName||"").toLowerCase()==="li"){hasListItem=true;break}if(!hasListItem&&otherList.parentNode)otherList.parentNode.removeChild(otherList);
			var caretText=lastText(definitionItem),range=document.createRange();if(caretText){range.setStart(caretText,caretText.data.length);range.collapse(true);sel.removeAllRanges();sel.addRange(range)}else sel.collapse(definitionItem,definitionItem.childNodes.length);return true
		})()`
		if joined, joinErr := rt.EvaluateUserInput(definitionListToListJoinScript, inputType); joinErr == nil && joined == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		definitionListJoinScript := `(function(){
			var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;if(!node||node.nodeType!==3)return false;
			var item=node.parentNode;while(item&&item!==host&&!/^(dt|dd)$/i.test(String(item.localName||"")))item=item.parentNode;
			if(!item||item===host||!item.parentNode||String(item.parentNode.localName||"").toLowerCase()!=="dl")return false;
			var currentList=item.parentNode,firstText=function(root){if(root.nodeType===3)return root;for(var child=root.firstChild;child;child=child.nextSibling){var found=firstText(child);if(found)return found}return null},lastText=function(root){if(root.nodeType===3)return root;for(var child=root.lastChild;child;child=child.previousSibling){var found=lastText(child);if(found)return found}return null};
			var sourceList,sourceItem,destinationItem;
			if(` + strconv.FormatBool(forward) + `){
				if(lastText(item)!==node||offset!==node.data.length||currentList.lastElementChild!==item)return false;
				sourceList=currentList.nextSibling;while(sourceList&&sourceList.nodeType===3&&!sourceList.data.trim())sourceList=sourceList.nextSibling;
				if(!sourceList||String(sourceList.localName||"").toLowerCase()!=="dl")return false;
				sourceItem=sourceList.firstElementChild;destinationItem=item;
			}else{
				if(firstText(item)!==node||offset!==0||currentList.firstElementChild!==item)return false;
				sourceList=currentList.previousSibling;while(sourceList&&sourceList.nodeType===3&&!sourceList.data.trim())sourceList=sourceList.previousSibling;
				if(!sourceList||String(sourceList.localName||"").toLowerCase()!=="dl")return false;
				sourceItem=item;destinationItem=sourceList.lastElementChild;
			}
			if(!sourceItem||!destinationItem||!/^(dt|dd)$/i.test(String(sourceItem.localName||""))||!/^(dt|dd)$/i.test(String(destinationItem.localName||""))||sourceItem.isContentEditable===false||destinationItem.isContentEditable===false)return false;
			var preserve=function(el){try{return /^(pre|pre-wrap|break-spaces)$/.test(String(getComputedStyle(el).whiteSpace||"normal").toLowerCase())}catch(_){return String(el.localName||"").toLowerCase()==="pre"}};
			var destinationText=lastText(destinationItem),sourceText=firstText(sourceItem);if(!destinationText||!sourceText)return false;
			if(!preserve(destinationItem)&&!preserve(sourceItem)){destinationText.data=destinationText.data.replace(/[\t\n\f\r ]+$/g,"");sourceText.data=sourceText.data.replace(/^[\t\n\f\r ]+/,"")}
			while(sourceItem.firstChild){var child=sourceItem.firstChild;if(destinationItem.lastChild&&destinationItem.lastChild.nodeType===3&&child.nodeType===3){destinationItem.lastChild.data+=child.data;sourceItem.removeChild(child)}else destinationItem.appendChild(child)}
			sourceList.removeChild(sourceItem);if(!sourceList.querySelector("dt,dd")&&sourceList.parentNode)sourceList.parentNode.removeChild(sourceList);
			var caretText=lastText(destinationItem),caret=document.createRange();if(!caretText)return false;caret.setStart(caretText,caretText.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);return true
		})()`
		if joined, joinErr := rt.EvaluateUserInput(definitionListJoinScript, inputType); joinErr == nil && joined == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
	}
	emptyListDeleteScript := `(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;var item=sel.anchorNode;while(item&&item!==host&&String(item.localName||"").toLowerCase()!=="li")item=item.parentNode;if(!item||item===host||!item.parentNode)return false;var list=item.parentNode,name=String(list.localName||"").toLowerCase();if(name!=="ul"&&name!=="ol")return false;var hasBreak=false;for(var child=item.firstChild;child;child=child.nextSibling){if(child.nodeType===3&&!child.data.trim())continue;if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br"){hasBreak=true;continue}return false}if(!hasBreak||list.childNodes.length!==1)return false;var owner=list.parentNode;if(!owner)return false;var index=Array.prototype.indexOf.call(owner.childNodes,list);owner.removeChild(list);var ownerName=String(owner.localName||"").toLowerCase();if(ownerName==="ul"||ownerName==="ol"){var placeholder=document.createElement("li");placeholder.appendChild(document.createElement("br"));owner.insertBefore(placeholder,owner.childNodes[index]||null)}else if(ownerName==="li"&&!owner.firstChild)owner.appendChild(document.createElement("br"));else if(owner.isContentEditable&&!owner.firstChild)owner.appendChild(document.createElement("br"));sel.collapse(owner,index);return true})()`
	if removed, removeErr := rt.EvaluateUserInput(emptyListDeleteScript, inputType); removeErr == nil && removed == "true" {
		if host.IsConnected() {
			rt.DispatchTrustedInput(host, nil, inputType, false)
		}
		return true
	}
	if forward && !deleteWord && !softLine {
		removeEmptyPlaceholderBeforeNonEditableBlockScript := `(function(){
			var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;if(!node)return false;
			var blocks={address:1,blockquote:1,dd:1,div:1,dl:1,dt:1,li:1,p:1,pre:1};
			var block=node.nodeType===3?node.parentNode:node;while(block&&block!==host&&!blocks[String(block.localName||"").toLowerCase()])block=block.parentNode;
			if(!block||block===host||offset!==0)return false;
			var prefix=document.createRange();prefix.setStart(block,0);prefix.setEnd(node,offset);if(prefix.toString()!=="")return false;
			var previous=block.previousSibling;while(previous&&previous.nodeType===3&&!previous.data.trim())previous=previous.previousSibling;
			if(!previous||previous.nodeType!==1||previous.isContentEditable!==false)return false;
			var empty=previous.previousSibling;while(empty&&empty.nodeType===3&&!empty.data.trim())empty=empty.previousSibling;
			if(!empty||empty.parentNode!==block.parentNode||empty.nodeType!==1||!blocks[String(empty.localName||"").toLowerCase()]||empty.isContentEditable===false)return false;
			var hasBreak=false,onlyPlaceholder=true;var inspect=function(root){for(var child=root.firstChild;child;child=child.nextSibling){if(child.nodeType===3){if(child.data.trim())return false;continue}if(child.nodeType!==1)return false;if(String(child.localName||"").toLowerCase()==="br"){hasBreak=true;continue}if(child.isContentEditable===false||!inspect(child))return false}return true};
			if(!inspect(empty)||!hasBreak||!onlyPlaceholder)return false;
			var parent=empty.parentNode,index=Array.prototype.indexOf.call(parent.childNodes,empty);parent.removeChild(empty);sel.collapse(parent,index);return true
		})()`
		if removed, removeErr := rt.EvaluateUserInput(removeEmptyPlaceholderBeforeNonEditableBlockScript, inputType); removeErr == nil && removed == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
	}
	if forward && !deleteWord && !softLine {
		mergeListItemLineBreakScript := `(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;var node=sel.anchorNode,offset=sel.anchorOffset,item=node;while(item&&item!==host&&String(item.localName||"").toLowerCase()!=="li")item=item.parentNode;if(!item||item===host||!item.parentNode)return false;var list=item.parentNode,name=String(list.localName||"").toLowerCase();if(name!=="ul"&&name!=="ol")return false;var rest=document.createRange();rest.setStart(node,offset);rest.setEnd(item,item.childNodes.length);if(rest.toString()!=="")return false;var next=item.nextElementSibling;if(!next||String(next.localName||"").toLowerCase()!=="li"||next.isContentEditable===false)return false;var allowed=function(el){for(var c=el.firstChild;c;c=c.nextSibling)if(c.nodeType!==3&&!(c.nodeType===1&&String(c.localName||"").toLowerCase()==="br"))return false;return true};if(!allowed(item)||!allowed(next))return false;var br=null;for(var child=next.firstChild;child;child=child.nextSibling)if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br"){br=child;break}if(!br||br===next.firstChild||!br.nextSibling)return false;var tail=item.lastChild;if(tail&&tail.nodeType===1&&String(tail.localName||"").toLowerCase()==="br")item.removeChild(tail);while(next.firstChild&&next.firstChild!==br){var leading=next.firstChild;if(item.lastChild&&item.lastChild.nodeType===3&&leading.nodeType===3){item.lastChild.data+=leading.data;next.removeChild(leading)}else item.appendChild(leading)}next.removeChild(br);var text=item.lastChild;if(text&&text.nodeType===3){var caret=document.createRange();caret.setStart(text,text.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret)}return true})()`
		if merged, mergeErr := rt.EvaluateUserInput(mergeListItemLineBreakScript, inputType); mergeErr == nil && merged == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		mergeListItemScript := `(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;var node=sel.anchorNode,offset=sel.anchorOffset,item=node;while(item&&item!==host&&String(item.localName||"").toLowerCase()!=="li")item=item.parentNode;if(!item||item===host||!item.parentNode)return false;var list=item.parentNode,name=String(list.localName||"").toLowerCase();if(name!=="ul"&&name!=="ol")return false;var rest=document.createRange();rest.setStart(node,offset);rest.setEnd(item,item.childNodes.length);if(rest.toString()!=="")return false;var next=item.nextElementSibling;if(!next||String(next.localName||"").toLowerCase()!=="li"||next.isContentEditable===false)return false;var onlyText=function(el){for(var child=el.firstChild;child;child=child.nextSibling){if(child.nodeType===3)continue;if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br")continue;return false}return true};var block=item.childNodes.length===1?item.firstChild:null;if(block&&block.nodeType===1&&String(block.localName||"").toLowerCase()==="p"&&onlyText(block)&&onlyText(next)){var blockTail=block.lastChild;if(blockTail&&blockTail.nodeType===1&&String(blockTail.localName||"").toLowerCase()==="br"){block.removeChild(blockTail);blockTail=block.lastChild}while(next.firstChild){var child=next.firstChild;if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br"){next.removeChild(child);continue}if(blockTail&&blockTail.nodeType===3&&child.nodeType===3){blockTail.data+=child.data;next.removeChild(child)}else{block.appendChild(child);blockTail=child}}list.removeChild(next);var blockText=block.lastChild;if(blockText&&blockText.nodeType===3){var blockCaret=document.createRange();blockCaret.setStart(blockText,blockText.data.length);blockCaret.collapse(true);sel.removeAllRanges();sel.addRange(blockCaret)}return true}var nextBlock=next.childNodes.length===1?next.firstChild:null;if(onlyText(item)&&nextBlock&&nextBlock.nodeType===1&&String(nextBlock.localName||"").toLowerCase()==="p"&&onlyText(nextBlock)){var itemTail=item.lastChild;if(itemTail&&itemTail.nodeType===1&&String(itemTail.localName||"").toLowerCase()==="br"){item.removeChild(itemTail);itemTail=item.lastChild}while(nextBlock.firstChild){var child=nextBlock.firstChild;if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br"){nextBlock.removeChild(child);continue}if(itemTail&&itemTail.nodeType===3&&child.nodeType===3){itemTail.data+=child.data;nextBlock.removeChild(child)}else{item.appendChild(child);itemTail=child}}list.removeChild(next);var itemText=item.lastChild;if(itemText&&itemText.nodeType===3){var itemCaret=document.createRange();itemCaret.setStart(itemText,itemText.data.length);itemCaret.collapse(true);sel.removeAllRanges();sel.addRange(itemCaret)}return true}if(!onlyText(item)||!onlyText(next))return false;var tail=item.lastChild;if(tail&&tail.nodeType===1&&String(tail.localName||"").toLowerCase()==="br")item.removeChild(tail);var head=next.firstChild;if(head&&head.nodeType===1&&String(head.localName||"").toLowerCase()==="br")next.removeChild(head);while(next.firstChild)item.appendChild(next.firstChild);list.removeChild(next);var text=item.lastChild;if(text&&text.nodeType===3){var caret=document.createRange();caret.setStart(text,text.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret)}else sel.collapse(item,item.childNodes.length);return true})()`
		if merged, mergeErr := rt.EvaluateUserInput(mergeListItemScript, inputType); mergeErr == nil && merged == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
	}
	if !forward && !deleteWord {
		joinPreviousLineBreakScript := `(function(){
			var host=document.activeElement,sel=getSelection();
			if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;if(!node||node.nodeType!==3||!node.parentNode)return false;
			if(node.data.slice(0,offset).trim()!=="")return false;
			var parent=node.parentNode,previous=node.previousSibling,trimBeforeBreak=false;
			if(!previous||previous.nodeType!==1||!/^(br|hr)$/i.test(String(previous.localName||"")))return false;
			var br=previous;
			while(br&&br.nodeType===1&&/^(br|hr)$/i.test(String(br.localName||""))){if(String(br.localName||"").toLowerCase()==="hr")trimBeforeBreak=true;var before=br.previousSibling;br.parentNode.removeChild(br);br=before}
			while(br&&br.nodeType===3&&!br.data.trim()){var beforeSpace=br.previousSibling;br.parentNode.removeChild(br);br=beforeSpace}
			node.data=node.data.replace(/^[\t\n\f\r ]+/,"");
			if(br&&br.nodeType===3){if(trimBeforeBreak)br.data=br.data.replace(/[\t\n\f\r ]+$/g,"");br.data+=node.data;parent.removeChild(node);node=br;offset=node.data.length}
			var caret=document.createRange();caret.setStart(node,offset);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);return true
		})()`
		if joined, joinErr := rt.EvaluateUserInput(joinPreviousLineBreakScript, inputType); joinErr == nil && joined == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		removeEmptyParagraphScript := `(function(){
			var host=document.activeElement,sel=getSelection();
			if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;if(!node)return false;
			var blockNames={address:1,blockquote:1,dd:1,div:1,dt:1,li:1,p:1,pre:1};
			var block=node.nodeType===3?node.parentNode:node;while(block&&block!==host&&!blockNames[String(block.localName||"").toLowerCase()])block=block.parentNode;
			if(!block||block===host||!block.parentNode)return false;
			var prefix=document.createRange();prefix.setStart(block,0);prefix.setEnd(node,offset);if(prefix.toString()!=="")return false;
			var hasPlaceholder=false;
			var empty=function(root){for(var child=root.firstChild;child;child=child.nextSibling){if(child.nodeType===3){if(child.data.trim())return false;continue}if(child.nodeType!==1)return false;var name=String(child.localName||"").toLowerCase();if(name==="br"){hasPlaceholder=true;continue}if(child.isContentEditable===false||!empty(child))return false}return true};
			if(!empty(block)||!hasPlaceholder)return false;
			var previous=block.previousSibling;while(previous&&previous.nodeType===3&&!previous.data.trim())previous=previous.previousSibling;
			if(!previous||previous.nodeType!==1||!blockNames[String(previous.localName||"").toLowerCase()])return false;
			var parent=block.parentNode,index=Array.prototype.indexOf.call(parent.childNodes,block);parent.removeChild(block);
			var caret=document.createRange();if(previous.lastChild&&previous.lastChild.nodeType===3)caret.setStart(previous.lastChild,previous.lastChild.data.length);else caret.setStart(parent,index);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);return true
		})()`
		if removed, removeErr := rt.EvaluateUserInput(removeEmptyParagraphScript, inputType); removeErr == nil && removed == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		joinListBoundaryScript := `(function(){
			var host=document.activeElement,sel=getSelection();
			if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;
			if(!node||node.nodeType!==3)return false;
			var listName=function(el){return el&&el.nodeType===1&&/^(ul|ol)$/i.test(String(el.localName||""))};
			var blockName=function(el){return el&&el.nodeType===1&&/^(address|blockquote|dd|div|dl|dt|li|p|pre)$/i.test(String(el.localName||""))};
			var firstText=function(root){if(!root)return null;if(root.nodeType===3)return root;for(var c=root.firstChild;c;c=c.nextSibling){var found=firstText(c);if(found)return found}return null};
			var lastText=function(root){if(!root)return null;if(root.nodeType===3)return root;for(var c=root.lastChild;c;c=c.previousSibling){var found=lastText(c);if(found)return found}return null};
			var whiteSpace=function(el){try{return String(getComputedStyle(el).whiteSpace||"normal").toLowerCase()}catch(_){return String(el.localName||"").toLowerCase()==="pre"?"pre":"normal"}};
			var preserve=function(el){return /^(pre|pre-wrap|break-spaces)$/.test(whiteSpace(el))||String(el.localName||"").toLowerCase()==="pre"};
			var item=node.parentNode;while(item&&item!==host&&String(item.localName||"").toLowerCase()!=="li")item=item.parentNode;
			if(item&&item!==host&&item.parentNode&&listName(item.parentNode)){
				var list=item.parentNode;if(list.firstElementChild!==item)return false;
				var prefix=document.createRange();prefix.setStart(item,0);prefix.setEnd(node,offset);if(prefix.toString().trim()!=="")return false;
				var previous=list.previousSibling;while(previous&&previous.nodeType===3&&!previous.data.trim())previous=previous.previousSibling;
				if(!previous||previous.isContentEditable===false||blockName(previous))return false;
				var leading=firstText(item),itemTail=lastText(item),trailing=lastText(previous);if(!leading||!itemTail||!trailing)return false;
				var following=list.nextSibling;while(following&&following.nodeType===3&&!following.data.trim())following=following.nextSibling;
				if(!preserve(item)&&!preserve(previous)){leading.data=leading.data.replace(/^[\t\n\f\r ]+/g,"");itemTail.data=itemTail.data.replace(/[\t\n\f\r ]+$/g,"");trailing.data=trailing.data.replace(/[\t\n\f\r ]+$/g,"");var afterText=firstText(following);if(afterText)afterText.data=afterText.data.replace(/^[\t\n\f\r ]+/,"")}
				while(item.firstChild)list.parentNode.insertBefore(item.firstChild,list);
				list.removeChild(item);if(!list.querySelector("li"))list.parentNode.removeChild(list);
				var caretText=lastText(previous),caret=document.createRange();if(!caretText)return false;caret.setStart(caretText,caretText.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);return true
			}
			if(node.data.slice(0,offset).trim()!=="")return false;
			var previousList=node.previousSibling;while(previousList&&previousList.nodeType===3&&!previousList.data.trim())previousList=previousList.previousSibling;
			if(!listName(previousList))return false;
			var lastItem=previousList.lastElementChild;if(!lastItem||String(lastItem.localName||"").toLowerCase()!=="li"||lastItem.isContentEditable===false)return false;
			var previousText=lastText(lastItem);if(!previousText)return false;
			if(!preserve(lastItem)){previousText.data=previousText.data.replace(/[\t\n\f\r ]+$/g,"");node.data=node.data.replace(/^[\t\n\f\r ]+/,"")}
			previousText.data+=node.data;if(node.parentNode)node.parentNode.removeChild(node);
			var caret=document.createRange();caret.setStart(previousText,previousText.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);return true
		})()`
		if joined, joinErr := rt.EvaluateUserInput(joinListBoundaryScript, inputType); joinErr == nil && joined == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		inlineDeleteScript := `(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;var node=sel.anchorNode,offset=sel.anchorOffset;if(!node||node.nodeType!==3)return false;var parent=node.parentNode,candidate=null,index=-1;if(offset===0&&node.previousSibling&&node.previousSibling.nodeType===1){candidate=node.previousSibling;index=Array.prototype.indexOf.call(parent.childNodes,candidate)}else if(offset===node.data.length&&node.data.length===1){var inline=parent;while(inline&&inline!==host&&inline.parentNode!==host&&/^(span|b|i|u|em|strong|small|code|font|mark|sub|sup|s|strike)$/.test(String(inline.localName||"").toLowerCase())&&inline.textContent===node.data){candidate=inline;parent=inline.parentNode;index=Array.prototype.indexOf.call(parent.childNodes,inline);break}}if(!candidate||index<0||candidate.isContentEditable===false)return false;var name=String(candidate.localName||"").toLowerCase();if(name!=="br"&&name!=="hr"&&name!=="img"&&name!=="span"&&name!=="b"&&name!=="i"&&name!=="u"&&name!=="em"&&name!=="strong"&&name!=="small"&&name!=="code"&&name!=="font"&&name!=="mark"&&name!=="sub"&&name!=="sup"&&name!=="s"&&name!=="strike")return false;parent.removeChild(candidate);sel.collapse(parent,index);return true})()`
		inlineDeleted, inlineErr := rt.EvaluateUserInput(inlineDeleteScript, inputType)
		if inlineErr == nil && inlineDeleted == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		mergeListItemLineBreakScript := `(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;var node=sel.anchorNode,offset=sel.anchorOffset,item=node;while(item&&item!==host&&String(item.localName||"").toLowerCase()!=="li")item=item.parentNode;if(!item||item===host||!item.parentNode||node.nodeType!==3||offset!==0)return false;var list=item.parentNode,name=String(list.localName||"").toLowerCase();if(name!=="ul"&&name!=="ol")return false;var prefix=document.createRange();prefix.setStart(item,0);prefix.setEnd(node,offset);if(prefix.toString()!=="")return false;var previous=item.previousElementSibling;if(!previous||String(previous.localName||"").toLowerCase()!=="li"||previous.isContentEditable===false)return false;var allowed=function(el){for(var c=el.firstChild;c;c=c.nextSibling)if(c.nodeType!==3&&!(c.nodeType===1&&String(c.localName||"").toLowerCase()==="br"))return false;return true};if(!allowed(item))return false;var br=null;for(var child=item.firstChild;child;child=child.nextSibling)if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br"){br=child;break}if(!br||br===item.firstChild||!br.nextSibling)return false;var target=previous; if(previous.childNodes.length===1&&previous.firstChild.nodeType===1&&String(previous.firstChild.localName||"").toLowerCase()==="p")target=previous.firstChild;if(!allowed(target))return false;var tail=target.lastChild;while(item.firstChild&&item.firstChild!==br){var leading=item.firstChild;if(tail&&tail.nodeType===3&&leading.nodeType===3){tail.data+=leading.data;item.removeChild(leading)}else{target.appendChild(leading);tail=leading}}item.removeChild(br);var text=target.lastChild;if(text&&text.nodeType===3){var caret=document.createRange();caret.setStart(text,text.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret)}return true})()`
		if merged, mergeErr := rt.EvaluateUserInput(mergeListItemLineBreakScript, inputType); mergeErr == nil && merged == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		mergeNestedListParagraphScript := `(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;var node=sel.anchorNode,offset=sel.anchorOffset,item=node;while(item&&item!==host&&String(item.localName||"").toLowerCase()!=="li")item=item.parentNode;if(!item||item===host||!item.parentNode||offset!==0||node.nodeType!==3)return false;var list=item.parentNode,name=String(list.localName||"").toLowerCase();if(name!=="ul"&&name!=="ol")return false;var prefix=document.createRange();prefix.setStart(item,0);prefix.setEnd(node,offset);if(prefix.toString()!=="")return false;var previous=item.previousElementSibling;if(!previous||String(previous.localName||"").toLowerCase()!=="li"||previous.isContentEditable===false)return false;var paragraph=previous.childNodes.length===1?previous.firstChild:null;if(!paragraph||paragraph.nodeType!==1||String(paragraph.localName||"").toLowerCase()!=="p")return false;var onlyText=function(el){for(var child=el.firstChild;child;child=child.nextSibling){if(child.nodeType===3)continue;if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br")continue;return false}return true};if(!onlyText(item)||!onlyText(paragraph))return false;var target=paragraph.lastChild;while(item.firstChild){var child=item.firstChild;if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br"){item.removeChild(child);continue}if(target&&target.nodeType===3&&child.nodeType===3){target.data+=child.data;item.removeChild(child)}else{paragraph.appendChild(child);target=child}}list.removeChild(item);if(target&&target.nodeType===3){var caret=document.createRange();caret.setStart(target,target.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret)}return true})()`
		if merged, mergeErr := rt.EvaluateUserInput(mergeNestedListParagraphScript, inputType); mergeErr == nil && merged == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		mergeScript := `(function(){var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;var node=sel.anchorNode,offset=sel.anchorOffset,blockNames={address:1,blockquote:1,dd:1,div:1,dl:1,dt:1,li:1,p:1,pre:1};var block=node&&node.nodeType===3?node.parentNode:node;while(block&&block!==host&&!blockNames[String(block.localName||"").toLowerCase()])block=block.parentNode;if(!block||block===host)return false;var emptyItem=block;while(emptyItem&&emptyItem!==host&&String(emptyItem.localName||"").toLowerCase()!=="li")emptyItem=emptyItem.parentNode;if(emptyItem&&emptyItem!==host&&emptyItem.parentNode&&(String(emptyItem.parentNode.localName||"").toLowerCase()==="ul"||String(emptyItem.parentNode.localName||"").toLowerCase()==="ol")){var emptyList=emptyItem.parentNode,onlyItem=true,hasBreak=false;for(var itemChild=emptyItem.firstChild;itemChild;itemChild=itemChild.nextSibling){if(itemChild.nodeType===3&&!itemChild.data.trim())continue;if(itemChild.nodeType===1&&String(itemChild.localName||"").toLowerCase()==="br"){hasBreak=true;continue}onlyItem=false;break}if(onlyItem&&hasBreak&&emptyList.childNodes.length===1){var listOwner=emptyList.parentNode;if(listOwner){var listIndex=Array.prototype.indexOf.call(listOwner.childNodes,emptyList);listOwner.removeChild(emptyList);if(String(listOwner.localName||"").toLowerCase()==="li"&&!listOwner.firstChild)listOwner.appendChild(document.createElement("br"));sel.collapse(listOwner,listIndex);return true}}}var prefix=document.createRange();prefix.setStart(block,0);prefix.setEnd(node,offset);if(prefix.toString().trim()!=="")return false;var previous=null;for(var current=block;current&&current!==host&&!previous;current=current.parentNode){var candidate=current.previousSibling;while(candidate&&candidate.nodeType===3&&!candidate.data.trim())candidate=candidate.previousSibling;if(candidate&&candidate.nodeType===1&&blockNames[String(candidate.localName||"").toLowerCase()])previous=candidate}if(!previous||previous.nodeType!==1||!blockNames[String(previous.localName||"").toLowerCase()])return false;var preserve=function(el){try{return /^(pre|pre-wrap|break-spaces)$/.test(getComputedStyle(el).whiteSpace)}catch(_){return el.localName==="pre"}};var trailing=previous.lastChild;if(trailing&&trailing.nodeType===1&&trailing.localName==="br")previous.removeChild(trailing);var oldText=previous.lastChild;if(oldText&&oldText.nodeType===3&&!preserve(previous))oldText.data=oldText.data.replace(/[ \t\r\n\f]+$/g,"");var firstText=block.firstChild;if(oldText&&oldText.nodeType===3&&firstText&&firstText.nodeType===3&&preserve(block)&&!preserve(previous)){var leadingRun=firstText.data.match(/^[ \t\r\n\f]+/);if(leadingRun){firstText.data=firstText.data.slice(leadingRun[0].length);oldText.data+=String.fromCharCode(160).repeat(Math.max(0,leadingRun[0].length-1))+(leadingRun[0].length>0?" ":"")}}if(firstText&&firstText.nodeType===3&&!preserve(block))firstText.data=firstText.data.replace(/^[ \t\r\n\f]+/g,"");if(oldText&&oldText.nodeType===3){while(block.firstChild&&block.firstChild.nodeType===3){var first=block.firstChild;oldText.data+=first.data;block.removeChild(first)}}while(block.firstChild)previous.appendChild(block.firstChild);var empty=block.parentNode;if(empty)empty.removeChild(block);while(empty&&empty!==host&&!empty.firstChild){var owner=empty.parentNode;if(!owner)break;owner.removeChild(empty);empty=owner}var caret=document.createRange();var text=previous.lastChild;if(text&&text.nodeType===3){caret.setStart(text,text.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret)}return true})()`
		inlineBlockJoinScript := `(function(){
			var host=document.activeElement,sel=getSelection();
			if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;
			var names={address:1,blockquote:1,dd:1,div:1,dl:1,dt:1,li:1,p:1,pre:1};
			var block=node&&node.nodeType===3?node.parentNode:node;
			while(block&&block!==host&&!names[String(block.localName||"").toLowerCase()])block=block.parentNode;
			if(!block||block===host||!block.parentNode)return false;
			var prefix=document.createRange();prefix.setStart(block,0);prefix.setEnd(node,offset);
			if(prefix.toString().trim()!=="")return false;
			var parent=block.parentNode,previous=block.previousSibling;
			while(previous&&previous.nodeType===3&&!previous.data.trim())previous=previous.previousSibling;
			if(!previous||previous.nodeType===1&&names[String(previous.localName||"").toLowerCase()]||previous.isContentEditable===false)return false;
			var firstText=function(root){if(!root)return null;if(root.nodeType===3)return root;for(var c=root.firstChild;c;c=c.nextSibling){var found=firstText(c);if(found)return found}return null};
			var lastText=function(root){if(!root)return null;if(root.nodeType===3)return root;for(var c=root.lastChild;c;c=c.previousSibling){var found=lastText(c);if(found)return found}return null};
			var oldText=lastText(previous),leading=firstText(block);
			if(!oldText||!leading)return false;
			var preserve=function(el){try{return /^(pre|pre-wrap|break-spaces)$/.test(getComputedStyle(el.nodeType===3?el.parentNode:el).whiteSpace)}catch(_){return String(el.localName||"").toLowerCase()==="pre"}};
			if(!preserve(previous))oldText.data=oldText.data.replace(/[ \t\r\n\f]+$/g,"");
			if(!preserve(block))leading.data=leading.data.replace(/^[ \t\r\n\f]+/g,"");
			var lastMoved=null;
			while(block.firstChild){var child=block.firstChild;if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br"){block.removeChild(child);break}parent.insertBefore(child,block);lastMoved=child}
			if(!block.firstChild)parent.removeChild(block);
			var caretText=lastText(lastMoved)||oldText,caret=document.createRange();
			caret.setStart(caretText,caretText.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);
			return true
		})()`
		if merged, mergeErr := rt.EvaluateUserInput(inlineBlockJoinScript, inputType); mergeErr == nil && merged == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		blockInlineJoinScript := `(function(){
			var host=document.activeElement,sel=getSelection();
			if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;
			var names={address:1,blockquote:1,dd:1,div:1,dl:1,dt:1,li:1,p:1,pre:1};
			var root=node,previous=null;
			while(root&&root!==host&&!previous){
				var candidate=root.previousSibling;
				while(candidate&&candidate.nodeType===3&&!candidate.data.trim())candidate=candidate.previousSibling;
				if(candidate&&candidate.nodeType===1&&names[String(candidate.localName||"").toLowerCase()])previous=candidate;
				else root=root.parentNode;
			}
			if(!root||root===host||!previous||root.nodeType===1&&names[String(root.localName||"").toLowerCase()]||previous.isContentEditable===false)return false;
			var prefix=document.createRange();prefix.setStart(root,0);prefix.setEnd(node,offset);
			if(prefix.toString().trim()!=="")return false;
			var firstText=function(el){if(!el)return null;if(el.nodeType===3)return el;for(var c=el.firstChild;c;c=c.nextSibling){var found=firstText(c);if(found)return found}return null};
			var lastText=function(el){if(!el)return null;if(el.nodeType===3)return el;for(var c=el.lastChild;c;c=c.previousSibling){var found=lastText(c);if(found)return found}return null};
			var leading=firstText(root),trailing=lastText(previous);
			if(!leading||!trailing)return false;
			var preserve=function(el){try{return /^(pre|pre-wrap|break-spaces)$/.test(getComputedStyle(el.nodeType===3?el.parentNode:el).whiteSpace)}catch(_){return String(el.localName||"").toLowerCase()==="pre"}};
			if(!preserve(root)&&!preserve(previous)){
				trailing.data=trailing.data.replace(/[ \t\r\n\f]+$/g,"");
				leading.data=leading.data.replace(/^[ \t\r\n\f]+/g,"");
			}
			var parent=root.parentNode,tail=previous.lastChild;
			if(tail&&tail.nodeType===1&&String(tail.localName||"").toLowerCase()==="br"){previous.removeChild(tail);tail=previous.lastChild}
			if(root.nodeType===3&&tail&&tail.nodeType===3){tail.data+=root.data;parent.removeChild(root)}else previous.appendChild(root);
			var caretText=lastText(previous),caret=document.createRange();
			caret.setStart(caretText,caretText.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);
			return true
		})()`
		if merged, mergeErr := rt.EvaluateUserInput(blockInlineJoinScript, inputType); mergeErr == nil && merged == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		merged, mergeErr := rt.EvaluateUserInput(mergeScript, inputType)
		if mergeErr == nil && merged == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
	}
	if forward && !deleteWord && !softLine {
		joinTrailingListItemInlineScript := `(function(){
			var host=document.activeElement,sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;if(!node||node.nodeType!==3||offset<0||offset>node.data.length||!/^[\t\n\f\r ]*$/.test(node.data.slice(offset)))return false;
			var item=node.parentNode;while(item&&item!==host&&String(item.localName||"").toLowerCase()!=="li")item=item.parentNode;
			if(!item||item===host||!item.parentNode)return false;var list=item.parentNode,listName=String(list.localName||"").toLowerCase();
			if((listName!=="ul"&&listName!=="ol")||list.lastElementChild!==item||item.isContentEditable===false)return false;
			var lastText=function(root){if(root.nodeType===3)return root;for(var child=root.lastChild;child;child=child.previousSibling){var found=lastText(child);if(found)return found}return null};
			if(lastText(item)!==node)return false;var whiteSpace="normal";try{whiteSpace=String(getComputedStyle(item).whiteSpace||"normal").toLowerCase()}catch(_){}
			if(/^(pre|pre-wrap|break-spaces)$/.test(whiteSpace)||String(item.localName||"").toLowerCase()==="pre")return false;
			var following=list.nextSibling,skipped=[];while(following&&following.nodeType===3&&!following.data.trim()){skipped.push(following);following=following.nextSibling}
			var blocks={address:1,article:1,aside:1,blockquote:1,dd:1,div:1,dl:1,dt:1,fieldset:1,figure:1,footer:1,form:1,hr:1,li:1,main:1,nav:1,ol:1,p:1,pre:1,section:1,table:1,ul:1};
			if(!following||following.nodeType===1&&(blocks[String(following.localName||"").toLowerCase()]||following.isContentEditable===false))return false;
			var isText=following.nodeType===3;if(!isText&&following.nodeType!==1)return false;
			var text=isText?following.data.replace(/^[\t\n\f\r ]+/,""):"";if(isText&&!text)return false;
			var safe=function(root){if(root.nodeType===1&&root.isContentEditable===false)return false;for(var child=root.firstChild;child;child=child.nextSibling)if(child.nodeType===1&&blocks[String(child.localName||"").toLowerCase()]||!safe(child))return false;return true};
			if(following.nodeType===1&&!safe(following))return false;
			node.data=node.data.slice(0,offset).replace(/[\t\n\f\r ]+$/g,"");for(var i=0;i<skipped.length;i++)if(skipped[i].parentNode)skipped[i].parentNode.removeChild(skipped[i]);
			if(isText)following.data=text;var previous=item.lastChild;
			if(previous&&previous.nodeType===3&&following.nodeType===3){previous.data+=following.data;following.parentNode.removeChild(following)}else item.appendChild(following);
			var caretText=lastText(item),caret=document.createRange();if(!caretText)return false;caret.setStart(caretText,caretText.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);return true
		})()`
		if joined, joinErr := rt.EvaluateUserInput(joinTrailingListItemInlineScript, inputType); joinErr == nil && joined == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		joinFollowingListItemScript := `(function(){
			var host=document.activeElement,sel=getSelection();
			if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;
			if(!node||node.nodeType!==3||offset<0||offset>node.data.length||!/^[\t\n\f\r ]*$/.test(node.data.slice(offset)))return false;
			var whiteSpace="normal";try{whiteSpace=String(getComputedStyle(node.parentNode).whiteSpace||"normal").toLowerCase()}catch(_){}
			if(/^(pre|pre-wrap|break-spaces)$/.test(whiteSpace)||String(node.parentNode.localName||"").toLowerCase()==="pre")return false;
			var cursor=node,list=null,owner=null,separators=[],breaks=0;
			while(cursor&&cursor!==host&&!list){
				var candidate=cursor.nextSibling;
				while(candidate&&candidate.nodeType===3&&!candidate.data.trim()){separators.push(candidate);candidate=candidate.nextSibling}
				if(candidate&&candidate.nodeType===1&&String(candidate.localName||"").toLowerCase()==="br"&&breaks===0){separators.push(candidate);breaks++;candidate=candidate.nextSibling;while(candidate&&candidate.nodeType===3&&!candidate.data.trim()){separators.push(candidate);candidate=candidate.nextSibling}}
				if(candidate&&candidate.nodeType===1&&/^(ul|ol)$/.test(String(candidate.localName||"").toLowerCase())){list=candidate;owner=cursor.parentNode;break}
				if(candidate)break;
				cursor=cursor.parentNode;
			}
			if(!list||!owner||!list.firstElementChild||String(list.firstElementChild.localName||"").toLowerCase()!=="li"||list.firstElementChild.isContentEditable===false)return false;
			var item=list.firstElementChild;
			var safe=function(root){for(var child=root.firstChild;child;child=child.nextSibling){if(child.nodeType===3)continue;if(child.nodeType!==1||/^(ul|ol|address|blockquote|dd|div|dl|dt|li|p|pre|table)$/.test(String(child.localName||"").toLowerCase())||child.isContentEditable===false||!safe(child))return false}return true};
			if(!safe(item))return false;
			var firstText=function(root){if(root.nodeType===3)return root;for(var child=root.firstChild;child;child=child.nextSibling){var found=firstText(child);if(found)return found}return null};
			var lastText=function(root){if(root.nodeType===3)return root;for(var child=root.lastChild;child;child=child.previousSibling){var found=lastText(child);if(found)return found}return null};
			var first=firstText(item),last=lastText(item);if(!first||!last)return false;
			var leading=first.data.match(/^[\t\n\f\r ]+/);if(leading)first.data=first.data.slice(leading[0].length);
			var trailing=last.data.match(/[\t\n\f\r ]+$/);if(trailing)last.data=last.data.slice(0,-trailing[0].length);
			if(!item.textContent)return false;
			var start=node.data.slice(0,offset).replace(/[\t\n\f\r ]+$/,"");node.data=start;
			for(var i=0;i<separators.length;i++)if(separators[i].parentNode)separators[i].parentNode.removeChild(separators[i]);
			var parent=list.parentNode,followingAfterList=list.nextSibling;
			while(item.firstChild)parent.insertBefore(item.firstChild,list);
			list.removeChild(item);
			if(!list.firstChild)parent.removeChild(list);
			if(!list.parentNode){var following=followingAfterList;while(following&&following.nodeType===3&&!following.data.trim()){var next=following.nextSibling;parent.removeChild(following);following=next}if(following&&following.nodeType===3)following.data=following.data.replace(/^[\t\n\f\r ]+/,"")}
			var caretText=last,caret=document.createRange();
			if(!caretText)return false;caret.setStart(caretText,caretText.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);
			return true
		})()`
		if joined, joinErr := rt.EvaluateUserInput(joinFollowingListItemScript, inputType); joinErr == nil && joined == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
		joinFollowingInlineScript := `(function(){
			var host=document.activeElement,sel=getSelection();
			if(!host||!host.isContentEditable||!sel||!sel.isCollapsed)return false;
			var node=sel.anchorNode,offset=sel.anchorOffset;
			if(!node)return false;
			var names={address:1,article:1,aside:1,blockquote:1,dd:1,div:1,dl:1,dt:1,fieldset:1,figcaption:1,figure:1,footer:1,form:1,h1:1,h2:1,h3:1,h4:1,h5:1,h6:1,header:1,hr:1,li:1,main:1,menu:1,nav:1,ol:1,p:1,pre:1,section:1,table:1,tbody:1,td:1,tfoot:1,th:1,thead:1,tr:1,ul:1};
			var block=node.nodeType===3?node.parentNode:node;
			while(block&&block!==host&&!names[String(block.localName||"").toLowerCase()])block=block.parentNode;
			if(!block||block===host)return false;
			var lastText=function(root){if(!root)return null;if(root.nodeType===3)return root;for(var child=root.lastChild;child;child=child.previousSibling){var found=lastText(child);if(found)return found}return null};
			var currentTrailingSpace=false;
			if(node.nodeType===3&&offset>=0&&offset<=node.data.length){currentTrailingSpace=offset<node.data.length&&/^[\t\n\f\r ]*$/.test(node.data.slice(offset))}
			var atBlockTail=node.nodeType===3&&(offset===node.data.length||currentTrailingSpace)&&lastText(block)===node;
			if(node===block&&node.nodeType===1){var hasTrailingBreak=false,tailOnly=true;for(var i=offset;i<block.childNodes.length;i++){var child=block.childNodes[i];if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br"){hasTrailingBreak=true;continue}if(child.nodeType===3&&!child.data.trim())continue;tailOnly=false;break}atBlockTail=hasTrailingBreak&&tailOnly}
			if(!atBlockTail)return false;
			var whiteSpace="normal";try{whiteSpace=String(getComputedStyle(block).whiteSpace||"normal").toLowerCase()}catch(_){}
			if(/^(pre|pre-wrap|break-spaces)$/.test(whiteSpace)||String(block.localName||"").toLowerCase()==="pre")return false;
			var next=block.nextSibling,skipped=[];
			while(next&&next.nodeType===3&&!next.data.trim()){skipped.push(next);next=next.nextSibling}
			if(!next||next.nodeType===1&&(names[String(next.localName||"").toLowerCase()]||String(next.localName||"").toLowerCase()==="br")||next.isContentEditable===false)return false;
			var isInlineText=next.nodeType===3;
			if(!isInlineText&&next.nodeType!==1)return false;
			var nextText=isInlineText?next.data.replace(/^[\t\n\f\r ]+/,""):"";
			if(isInlineText&&!nextText)return false;
			var safe=function(root){if(root.nodeType===1&&root.isContentEditable===false)return false;for(var child=root.firstChild;child;child=child.nextSibling)if(!safe(child))return false;return true};
			if(next.nodeType===1&&!safe(next))return false;
			if(currentTrailingSpace)node.data=node.data.slice(0,offset);
			var trailing=block.lastChild;
			if(trailing&&trailing.nodeType===1&&String(trailing.localName||"").toLowerCase()==="br"){block.removeChild(trailing)}
			for(var i=0;i<skipped.length;i++)block.parentNode.removeChild(skipped[i]);
			if(isInlineText)next.data=nextText;
			var tail=block.lastChild;
			if(tail&&tail.nodeType===3&&next.nodeType===3){tail.data+=next.data;next.parentNode.removeChild(next)}else block.appendChild(next);
			var caretText=lastText(block),caret=document.createRange();
			if(!caretText)return false;caret.setStart(caretText,caretText.data.length);caret.collapse(true);sel.removeAllRanges();sel.addRange(caret);
			return true
		})()`
		if joined, joinErr := rt.EvaluateUserInput(joinFollowingInlineScript, inputType); joinErr == nil && joined == "true" {
			if host.IsConnected() {
				rt.DispatchTrustedInput(host, nil, inputType, false)
			}
			return true
		}
	}
	backward := `if(n.nodeType===3){if(o===0)return false;var start=o-1;if(start>0){var before=n.data.charCodeAt(start-1),last=n.data.charCodeAt(start);if(before>=0xD800&&before<=0xDBFF&&last>=0xDC00&&last<=0xDFFF)start--}if(/[\t\n\f\r ]/.test(n.data[start]||"")){var whiteSpace="normal";try{whiteSpace=String(getComputedStyle(n.parentNode).whiteSpace||"normal").toLowerCase()}catch(_){};if(whiteSpace==="pre-line"){var crossedLineBreak=false;while(start>0&&/[\t\n\f\r ]/.test(n.data[start-1])){if(n.data[start-1]==="\n"){if(crossedLineBreak)break;crossedLineBreak=true}start--}}else{while(start>0&&/[\t\n\f\r ]/.test(n.data[start-1]))start--}}r.setStart(n,start)}else{if(o===0)return false;var prev=n.childNodes[o-1];if(!prev)return false;if(prev.nodeType===3){var len=prev.data.length;if(!len)return false;var start=len-1;if(start>0){var before=prev.data.charCodeAt(start-1),last=prev.data.charCodeAt(start);if(before>=0xD800&&before<=0xDBFF&&last>=0xDC00&&last<=0xDFFF)start--}r.setStart(prev,start)}else if(prev.nodeType===1&&/^(br|hr|img|input|video|audio|iframe|object|embed)$/i.test(String(prev.localName||""))){r.setStartBefore(prev);r.setEndAfter(prev)}else{r.selectNodeContents(prev)}}`
	forwardDelete := `if(n.nodeType===3){var preLine=false;try{preLine=getComputedStyle(n.parentNode).whiteSpace==="pre-line"}catch(_){};if(o>=n.data.length||/^[\t\n\f\r ]*$/.test(n.data.slice(o))||(preLine&&/[\t\n\f\r ]/.test(n.data[o]||""))){var blockNames={address:1,blockquote:1,dd:1,div:1,dl:1,dt:1,li:1,p:1,pre:1};var block=n.parentNode;while(block&&block!==host&&!blockNames[String(block.localName||"").toLowerCase()])block=block.parentNode;var nextBlock=null,cursor=n;while(cursor&&cursor!==host&&!nextBlock){var candidate=cursor.nextSibling;while(candidate&&candidate.nodeType===3&&!candidate.data.trim())candidate=candidate.nextSibling;if(candidate&&candidate.nodeType===1&&blockNames[String(candidate.localName||"").toLowerCase()])nextBlock=candidate;else cursor=cursor.parentNode}if(nextBlock){var firstText=function(root){if(!root)return null;if(root.nodeType===3)return root;if(root.nodeType===1&&root!==host&&root.getAttribute&&root.getAttribute("contenteditable")==="false")return null;for(var child=root.firstChild;child;child=child.nextSibling){var found=firstText(child);if(found)return found}return null};var nextText=firstText(nextBlock);if(!nextText)return false;var whiteSpace=function(el){try{return String(getComputedStyle(el).whiteSpace||"").toLowerCase()}catch(_){return String(el.localName||"").toLowerCase()==="pre"?"pre":"normal"}};var preserves=function(value,el){return /^(pre|pre-wrap|break-spaces)$/.test(value)||String(el.localName||"").toLowerCase()==="pre"};var startOffset=o,currentWhiteSpace=whiteSpace(block);if(!preserves(currentWhiteSpace,block)&&/^[\t\n\f\r ]*$/.test(n.data.slice(o))){while(startOffset>0&&/[\t\n\f\r ]/.test(n.data[startOffset-1]))startOffset--;r.setStart(n,startOffset)}var endOffset=0,destinationWhiteSpace=whiteSpace(nextBlock);if(!preserves(destinationWhiteSpace,nextBlock)){while(endOffset<nextText.data.length&&/[\t\n\f\r ]/.test(nextText.data[endOffset]))endOffset++}r.setEnd(nextText,endOffset)}else if(preLine&&/[\t\n\f\r ]/.test(n.data[o]||"")){var end=o,sawNewline=false;while(end<n.data.length){var ch=n.data[end];if(ch==="\n"){if(sawNewline)break;sawNewline=true;end++;continue}if(/[\t\f\r ]/.test(ch)){end++;continue}break}r.setEnd(n,end)}else{var cursor=n,next=null;while(cursor&&cursor!==host&&!next){var candidate=cursor.nextSibling;while(candidate&&candidate.nodeType===3&&!candidate.data.length)candidate=candidate.nextSibling;if(candidate&&candidate.nodeType===1&&String(candidate.localName||"").toLowerCase()==="br"){var trailing=true;for(var rest=candidate.nextSibling;rest;rest=rest.nextSibling)if(!(rest.nodeType===1&&String(rest.localName||"").toLowerCase()==="br")){trailing=false;break}if(trailing){cursor=cursor.parentNode;continue}}if(candidate)next=candidate;else cursor=cursor.parentNode}if(!next||next.nodeType===1&&next.isContentEditable===false)return false;if(next.nodeType===3){if(!next.data.length)return false;var end=1;if(next.data.length>1){var first=next.data.charCodeAt(0),second=next.data.charCodeAt(1);if(first>=0xD800&&first<=0xDBFF&&second>=0xDC00&&second<=0xDFFF)end++}r.setEnd(next,end)}else if(next.nodeType===1&&/^(br|hr|img|input|video|audio|iframe|object|embed)$/.test(String(next.localName||"").toLowerCase())){}else{r.selectNodeContents(next)}}}else{var end=o+1;if(end<n.data.length){var first=n.data.charCodeAt(o),nextCode=n.data.charCodeAt(end);if(first>=0xD800&&first<=0xDBFF&&nextCode>=0xDC00&&nextCode<=0xDFFF)end++}r.setEnd(n,end)}}else{var next=n.childNodes[o];if(next){if(next.nodeType===3){if(!next.data.length)return false;var end=1;if(next.data.length>1){var first=next.data.charCodeAt(0),second=next.data.charCodeAt(1);if(first>=0xD800&&first<=0xDBFF&&second>=0xDC00&&second<=0xDFFF)end++}r.setEnd(next,end)}else if(next.nodeType===1&&/^(br|hr|img|input|video|audio|iframe|object|embed)$/.test(String(next.localName||"").toLowerCase())){}else{r.selectNodeContents(next)}}}`
	backwardWord := `if(n.nodeType===3){var texts=[];var collect=function(node){if(!node)return;if(node.nodeType===3){texts.push(node);return}if(node!==host&&node.nodeType===1&&node.hasAttribute("contenteditable")&&node.getAttribute("contenteditable")==="false")return;for(var child=node.firstChild;child;child=child.nextSibling)collect(child)};collect(host);var index=texts.indexOf(n),current=n,start=o;if(index<0)return false;while(true){while(start>0&&!/\s/.test(current.data[start-1]))start--;if(start>0)break;if(index===0)break;var previous=texts[index-1];if(!previous||!previous.data.length)break;var previousOffset=previous.data.length;if(/\s/.test(previous.data[previousOffset-1]))break;index--;current=previous;start=previousOffset}r.setStart(current,start)}else{if(o===0)return false;var prev=n.childNodes[o-1];if(!prev)return false;r.selectNodeContents(prev)}`
	forwardWord := `if(n.nodeType===3){var end=o;while(end<n.data.length&&!/\s/.test(n.data[end]))end++;while(end<n.data.length&&/\s/.test(n.data[end]))end++;r.setEnd(n,end)}else{if(o>=n.childNodes.length)return false;var next=n.childNodes[o];if(!next)return false;r.selectNodeContents(next)}`
	softLineForward := `if(n.nodeType===3){var end=n.data.length;try{var whiteSpace=String(getComputedStyle(n.parentNode).whiteSpace||"");if(/^(pre|pre-wrap|pre-line|break-spaces)$/.test(whiteSpace)){var newline=n.data.indexOf("\n",o);if(newline>=0)end=newline}}catch(_){};r.setEnd(n,end)}else{var block=n.nodeType===1?n:n.parentNode;var endText=null;var find=function(root){for(var child=root.firstChild;child;child=child.nextSibling){if(child.nodeType===1&&String(child.localName||"").toLowerCase()==="br")return true;if(child.nodeType===1&&child.isContentEditable===false)continue;if(find(child))return true;if(child.nodeType===3)endText=child}return false};while(block&&block!==host&&!/^(address|blockquote|dd|div|dl|dt|li|p|pre)$/.test(String(block.localName||"").toLowerCase()))block=block.parentNode;if(!block)return false;find(block);if(!endText)return false;r.setEnd(endText,endText.data.length)}`
	selectAdjacent := backward
	if softLine && forward {
		selectAdjacent = softLineForward
	} else if deleteWord && forward {
		selectAdjacent = forwardWord
	} else if deleteWord {
		selectAdjacent = backwardWord
	} else if forward {
		selectAdjacent = forwardDelete
	}
	script := `(function(){var host=document.activeElement;var sel=getSelection();if(!host||!host.isContentEditable||!sel||!sel.rangeCount)return false;if(sel.rangeCount>1){var cellFor=function(node){for(;node&&node!==host;node=node.parentNode)if(node.nodeType===1&&/^(td|th)$/i.test(String(node.localName||"")))return node;return null};var isCellRange=function(range){if(!range||range.collapsed)return false;var container=range.startContainer;if(container===range.endContainer&&container.nodeType===1&&String(container.localName||"").toLowerCase()==="tr"&&range.endOffset===range.startOffset+1){var selectedCell=container.childNodes[range.startOffset];return !!selectedCell&&selectedCell.nodeType===1&&/^(td|th)$/i.test(String(selectedCell.localName||""))}var startCell=cellFor(range.startContainer);return !!startCell&&cellFor(range.endContainer)===startCell};var tableCells=true;for(var i=0;i<sel.rangeCount;i++)if(!isCellRange(sel.getRangeAt(i))){tableCells=false;break}if(tableCells)return document.execCommand("delete",false,null)}var r=sel.getRangeAt(0).cloneRange();if(r.collapsed){var n=r.startContainer,o=r.startOffset;` + selectAdjacent + `}sel.removeAllRanges();sel.addRange(r);return document.execCommand("delete",false,null)})()`
	v, err := rt.EvaluateUserInput(script, inputType)
	if err != nil {
		return false
	}
	if v == "true" {
		return true
	}
	empty, emptyErr := rt.Evaluate(`(function(){var host=document.activeElement;if(!host||!host.isContentEditable||host.textContent!=="")return false;var visit=function(node){for(var child=node.firstChild;child;child=child.nextSibling){if(child.nodeType===1){if(String(child.localName||"").toLowerCase()!=="br")return false;if(!visit(child))return false}}return true};return visit(host)})()`)
	if emptyErr == nil && empty == "true" && host.IsConnected() {
		rt.DispatchTrustedInput(host, nil, inputType, false)
	}
	return false
}

// shim_darwin.m is the whole Objective-C half of v2: an NSWindow whose content
// layer shows a CGImage built from the frame path's composed buffer, a CVDisplayLink
// that turns the display's ticks into vsync events, and the AppKit input handlers
// that turn a trackpad, a mouse, a key, and a resize into the same event queue.
//
// The file is named _darwin rather than only tagged because a .m file is compiled
// by cgo on every platform that has cgo: on Linux CI, where clang will happily
// compile Objective-C but has no Cocoa headers, the name is what keeps it out of
// the build.
//
// Two things here are load-bearing for the frame path and are worth saying before
// the code says them again:
//
//   AppKit is called on the main thread only. Everything reachable from a goroutine
//   either touches plain C state under a mutex or dispatches a block to the main
//   queue, which is what lets the UI thread present without waiting for the display.
//
//   The pixels are copied once, into the shim's own surface, and only the rects that
//   changed are copied. That is not timidity about the copy: the frame path hands
//   Present the same backing store every frame and shifts it in place, so a CGImage
//   that referenced the Go buffer directly would have Core Animation reading page
//   content while the next frame was rewriting it. The damage-only upload costs the
//   exposed band - one 100px scroll at 1440x900@2 is 1.2 MB - and makes the racing
//   write impossible, because the memory CA reads is never written by anybody else.

#import "shim.h"

#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreVideo/CoreVideo.h>
#import <QuartzCore/QuartzCore.h>

#if __has_include(<UniformTypeIdentifiers/UniformTypeIdentifiers.h>)
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#define GOOSIE_HAS_UNIFORM_TYPE_IDENTIFIERS 1
#else
#define GOOSIE_HAS_UNIFORM_TYPE_IDENTIFIERS 0
#endif
#include <stdint.h>
#include <stdatomic.h>
#import <pthread.h>
#import <stdlib.h>
#import <string.h>

// The two sizes below are enum constants rather than static consts because they are
// array bounds in a struct: in C a const int is not a constant expression, and clang
// accepts the array anyway as a folded variable-length array - an extension, and one
// that would quietly make GoosieWindow's own layout depend on a compiler's patience.
enum {
	// kGoosieSurfaceSlots is how many pixel surfaces a window owns. Two would be a
	// double buffer; three is what keeps Present non-blocking when the display is
	// still committing the frame before last while the UI thread is already uploading
	// the next one. The extra surface costs one more frame of latency in memory and
	// buys back the rule that no call the UI thread makes waits on the display.
	kGoosieSurfaceSlots = 3,

	// kGoosieEventQueue is the event ring's depth. Vsyncs beyond it are dropped and
	// counted rather than queued, for the same reason the headless window drops them:
	// a tick nobody has taken yet is a frame the UI thread has already missed, and
	// keeping it would turn one slow frame into a backlog that skews every later
	// timing measurement.
	kGoosieEventQueue = 512,
	kGoosieIMEHold = 8
};

// kGoosieIdlePoll is how long the main loop waits for input before looking at the quit
// flag again. It is a latency ceiling on shutdown, not on drawing: a frame begins at a
// display-link tick and the display link does not answer to this loop.
static const double kGoosieIdlePoll = 0.02;

// ---------------------------------------------------------------------------
// accessibility
// ---------------------------------------------------------------------------

// The published tree is the one AppKit object graph the frame path hands over.
// Nodes with stable identifiers are reused and updated on later publishes, which
// lets assistive clients keep referencing persistent controls such as the address
// field while their value or focus changes. Anonymous nodes are rebuilt. Strings
// are copied into NSStrings and the flat C snapshot freed after each publish, so
// nothing here points at Go memory.

static char *goosieAxCopy(const char *s) { return s ? strdup(s) : NULL; }

typedef struct GoosieAxSnapshot {
	GoosieAxNode *nodes;
	int n;
} GoosieAxSnapshot;

// GoosieAxSnapshotFree frees a snapshot and the strings inside it. Safe with NULL.
static void GoosieAxSnapshotFree(GoosieAxSnapshot *snap) {
	if (!snap) return;
	for (int i = 0; i < snap->n; i++) {
		free((void *)snap->nodes[i].identifier);
		free((void *)snap->nodes[i].label);
		free((void *)snap->nodes[i].value);
		free((void *)snap->nodes[i].href);
		free((void *)snap->nodes[i].value_text);
	}
	free(snap->nodes);
	free(snap);
}

// axRoleName maps a GoosieAxRole onto the role string AppKit reports. The web area
// is spelled out because AppKit exports no constant for it; it is the role both
// WebKit and Chromium report for a document's content.
static NSString *axRoleName(int role) {
	switch (role) {
		case GOOSIE_AX_DOCUMENT: return @"AXWebArea";
		case GOOSIE_AX_GROUP: return NSAccessibilityGroupRole;
		case GOOSIE_AX_STATIC_TEXT: return NSAccessibilityStaticTextRole;
		case GOOSIE_AX_LINK: return NSAccessibilityLinkRole;
		case GOOSIE_AX_BUTTON: return NSAccessibilityButtonRole;
		case GOOSIE_AX_IMAGE: return NSAccessibilityImageRole;
		case GOOSIE_AX_TEXT_FIELD: return NSAccessibilityTextFieldRole;
		case GOOSIE_AX_SEARCH: return NSAccessibilityGroupRole;
		case GOOSIE_AX_PROGRESS: return NSAccessibilityProgressIndicatorRole;
		case GOOSIE_AX_METER: return NSAccessibilityLevelIndicatorRole;
		case GOOSIE_AX_TAB_GROUP: return NSAccessibilityTabGroupRole;
		case GOOSIE_AX_TAB: return NSAccessibilityRadioButtonRole;
		case GOOSIE_AX_COMBO_BOX: return NSAccessibilityPopUpButtonRole;
		case GOOSIE_AX_OPTION: return NSAccessibilityMenuItemRole;
		case GOOSIE_AX_HEADING: return @"AXHeading";
		// NSAccessibilityListRole is the AppKit container role for a list of rows.
		// The string is not measured on this host - no assistive client runs in a
		// headless session - while the numeric code is pinned by the Go test.
		case GOOSIE_AX_LIST_BOX: return NSAccessibilityListRole;
		case GOOSIE_AX_NAVIGATION: return NSAccessibilityGroupRole;
		case GOOSIE_AX_MAIN: return NSAccessibilityGroupRole;
		case GOOSIE_AX_BANNER: return NSAccessibilityGroupRole;
		case GOOSIE_AX_CONTENTINFO: return NSAccessibilityGroupRole;
		case GOOSIE_AX_FORM: return NSAccessibilityGroupRole;
		case GOOSIE_AX_REGION: return NSAccessibilityGroupRole;
		case GOOSIE_AX_ARTICLE: return NSAccessibilityGroupRole;
		case GOOSIE_AX_COMPLEMENTARY: return NSAccessibilityGroupRole;
		case GOOSIE_AX_LIST: return NSAccessibilityListRole;
		case GOOSIE_AX_LISTITEM: return NSAccessibilityRowRole;
		case GOOSIE_AX_TABLE: return NSAccessibilityTableRole;
		case GOOSIE_AX_ROW: return NSAccessibilityRowRole;
		case GOOSIE_AX_CELL: return @"AXCell";
		case GOOSIE_AX_COLUMNHEADER: return @"AXColumnHeader";
		case GOOSIE_AX_ROWHEADER: return @"AXRowHeader";
		case GOOSIE_AX_ROWGROUP: return NSAccessibilityGroupRole;
		case GOOSIE_AX_CAPTION: return NSAccessibilityGroupRole;
		case GOOSIE_AX_TABPANEL: return @"AXTabPanel";
		case GOOSIE_AX_MENU: return NSAccessibilityMenuRole;
		case GOOSIE_AX_MENUBAR: return NSAccessibilityMenuRole;
		case GOOSIE_AX_MENUITEM: return NSAccessibilityMenuItemRole;
		case GOOSIE_AX_DIALOG: return @"AXDialog";
		case GOOSIE_AX_ALERTDIALOG: return @"AXDialog";
		case GOOSIE_AX_ALERT: return @"AXAlert";
		case GOOSIE_AX_SLIDER: return @"AXSlider";
		case GOOSIE_AX_SPINBUTTON: return @"AXStepper";
		case GOOSIE_AX_SEARCHBOX: return NSAccessibilityTextFieldRole;
		case GOOSIE_AX_CHECKBOX: return NSAccessibilityCheckBoxRole;
		case GOOSIE_AX_RADIO: return NSAccessibilityRadioButtonRole;
		case GOOSIE_AX_RADIOGROUP: return NSAccessibilityRadioGroupRole;
		case GOOSIE_AX_SWITCH: return NSAccessibilityCheckBoxRole;
		case GOOSIE_AX_TREE: return @"AXOutline";
		case GOOSIE_AX_TREEITEM: return NSAccessibilityRowRole;
		case GOOSIE_AX_SEPARATOR: return @"AXSeparator";
		case GOOSIE_AX_GRID: return NSAccessibilityTableRole;
		case GOOSIE_AX_GRIDCELL: return @"AXCell";
		case GOOSIE_AX_TREEGRID: return NSAccessibilityTableRole;
		case GOOSIE_AX_FIGURE: return NSAccessibilityGroupRole;
		case GOOSIE_AX_DATE: return NSAccessibilityTextFieldRole;
		case GOOSIE_AX_TIME: return NSAccessibilityTextFieldRole;
		case GOOSIE_AX_DATETIME: return NSAccessibilityTextFieldRole;
		case GOOSIE_AX_COLORWELL: return NSAccessibilityTextFieldRole;
		default: return NSAccessibilityUnknownRole;
	}
}

const char *GoosieAxRoleName(int role) {
	NSString *name = axRoleName(role);
	return name ? strdup([name UTF8String]) : NULL;
}

// GoosieAxElement is one published node as an assistive client sees it. It keeps
// its rect in the content view's own flipped, point-based space and converts on
// every query, so a window that has moved or changed displays reports the frame it
// is on now rather than the one it was built on - the reason this is a subclass
// rather than the frame-at-creation element AppKit's constructor hands out.
@class GoosieContentView;

@interface GoosieAxElement : NSAccessibilityElement
- (instancetype)initWithRole:(int)role
	              identifier:(NSString *)identifier
	                   flags:(int)flags
                      label:(NSString *)label
                      value:(NSString *)value
                       href:(NSString *)href
                      frame:(NSRect)frameInView
                       view:(NSView *)view
                    children:(NSArray *)children;
- (void)updateWithRole:(int)role
	            flags:(int)flags
	            label:(NSString *)label
	            value:(NSString *)value
	             href:(NSString *)href
	            frame:(NSRect)frameInView
	             view:(NSView *)view
	         children:(NSArray *)children;
- (BOOL)accessibilityPerformPress;
- (void)setAccessibilityValue:(id)value;
- (void)updateWithAxProps:(const GoosieAxNode *)node;
@end

static void goosieAXPress(GoosieContentView *view, NSRect rect);
static void goosieAXSetValue(GoosieContentView *view, NSRect rect, id value, BOOL addressField);

@implementation GoosieAxElement {
	int _role;
	int _flags;
	NSString *_identifier;
	NSString *_label;
	NSString *_value;
	NSString *_href;
	int _checkedState;
	double _minValue;
	BOOL _hasMinValue;
	double _maxValue;
	BOOL _hasMaxValue;
	double _valueNow;
	BOOL _hasValueNow;
	NSString *_valueText;
	BOOL _expanded;
	BOOL _hasExpanded;
	BOOL _modal;
	BOOL _hasModal;
	BOOL _required;
	BOOL _hasRequired;
	int _orientation;
	BOOL _propsLive;
	NSRect _frame;
	// The view outlives every element - the window's own retain is what keeps it
	// alive - so the reference is deliberately not retained: a retained view here
	// is a cycle, and the unretained one is always valid.
	NSView *_view;
	NSArray *_children;
}

- (instancetype)initWithRole:(int)role
	              identifier:(NSString *)identifier
	                   flags:(int)flags
                      label:(NSString *)label
                      value:(NSString *)value
                       href:(NSString *)href
                      frame:(NSRect)frameInView
                       view:(NSView *)view
                    children:(NSArray *)children {
	if ((self = [super init])) {
		_checkedState = -1;
		_identifier = [identifier copy];
		[self updateWithRole:role flags:flags label:label value:value href:href
		              frame:frameInView view:view children:children];
	}
	return self;
}

- (void)updateWithRole:(int)role
	            flags:(int)flags
	            label:(NSString *)label
	            value:(NSString *)value
	             href:(NSString *)href
	            frame:(NSRect)frameInView
	             view:(NSView *)view
	         children:(NSArray *)children {
	_role = role;
	_flags = flags;
	[_label release];
	_label = [label copy];
	[_value release];
	_value = [value copy];
	[_href release];
	_href = [href copy];
	_frame = frameInView;
	_view = view;
	[_children release];
	_children = [children copy];
}

- (void)updateWithAxProps:(const GoosieAxNode *)node {
	BOOL wasLive = _propsLive;
	int oldChecked = _checkedState;
	BOOL oldHasNow = _hasValueNow;
	double oldNow = _valueNow;
	_checkedState = node->checked_state;
	_minValue = node->min_value;
	_hasMinValue = node->has_min_value != 0;
	_maxValue = node->max_value;
	_hasMaxValue = node->has_max_value != 0;
	_valueNow = node->value_now;
	_hasValueNow = node->has_value_now != 0;
	[_valueText release];
	_valueText = node->value_text ? [[NSString alloc] initWithUTF8String:node->value_text] : nil;
	_expanded = node->expanded != 0;
	_hasExpanded = node->has_expanded != 0;
	_modal = node->modal != 0;
	_hasModal = node->has_modal != 0;
	_required = node->required != 0;
	_hasRequired = node->has_required != 0;
	_orientation = node->orientation;
	_propsLive = YES;
	if (wasLive && (oldChecked != _checkedState || oldHasNow != _hasValueNow ||
	    (oldHasNow && _hasValueNow && oldNow != _valueNow))) {
		NSAccessibilityPostNotification(self, NSAccessibilityValueChangedNotification);
	}
}

- (void)dealloc {
	[_identifier release];
	[_label release];
	[_value release];
	[_href release];
	[_valueText release];
	[_children release];
	[super dealloc];
}

// accessibilityFrame converts through the view into screen space. The accessibility
// APIs report frames with the origin at the top-left of the primary screen, which
// AppKit's convertRectToScreen does not produce directly - it speaks Cocoa's
// bottom-left convention - so the y is flipped here, the way every AX bridge does.
- (NSRect)accessibilityFrame {
	if (!_view) return NSZeroRect;
	NSRect win = [_view convertRect:_frame toView:nil];
	NSRect screen = [[_view window] convertRectToScreen:win];
	NSScreen *primary = [[NSScreen screens] firstObject];
	CGFloat h = primary ? primary.frame.size.height : 0;
	return NSMakeRect(screen.origin.x, h - screen.origin.y - screen.size.height,
			  screen.size.width, screen.size.height);
}

- (NSAccessibilityRole)accessibilityRole { return axRoleName(_role); }

- (NSString *)accessibilityIdentifier { return _identifier; }

- (NSString *)accessibilityLabel { return _label; }

- (id)accessibilityValue {
	if (_checkedState >= 0) return @(_checkedState);
	if (_hasValueNow) return @(_valueNow);
	if (_role == GOOSIE_AX_TAB) return @((_flags & GOOSIE_AX_SELECTED) != 0);
	// Keep an empty text field's AXValue present. AppKit otherwise treats a blank
	// omnibox as having no value attribute, so assistive clients cannot set it.
	if (_role == GOOSIE_AX_TEXT_FIELD) return _value ?: @"";
	return _value.length > 0 ? _value : [super accessibilityValue];
}

- (id)accessibilityMinValue { return _hasMinValue ? @(_minValue) : nil; }

- (id)accessibilityMaxValue { return _hasMaxValue ? @(_maxValue) : nil; }

- (NSString *)accessibilityValueDescription { return _valueText; }

- (BOOL)isAccessibilityExpanded { return _hasExpanded ? _expanded : NO; }

- (BOOL)isAccessibilityModal { return _hasModal ? _modal : NO; }

- (BOOL)isAccessibilityRequired { return _hasRequired ? _required : NO; }

- (NSAccessibilityOrientation)accessibilityOrientation {
	return (NSAccessibilityOrientation)_orientation;
}

- (NSURL *)accessibilityURL {
	return _href.length > 0 ? [NSURL URLWithString:_href] : nil;
}

- (BOOL)isAccessibilitySelected { return (_flags & GOOSIE_AX_SELECTED) != 0; }

- (BOOL)isAccessibilityEnabled { return (_flags & GOOSIE_AX_DISABLED) == 0; }

- (BOOL)isAccessibilityValueSettable { return _role == GOOSIE_AX_TEXT_FIELD; }

- (BOOL)accessibilityIsAttributeSettable:(NSAccessibilityAttributeName)attribute {
	if ([attribute isEqualToString:NSAccessibilityValueAttribute]) {
		return _role == GOOSIE_AX_TEXT_FIELD;
	}
	return [super accessibilityIsAttributeSettable:attribute];
}

- (void)accessibilitySetValue:(id)value forAttribute:(NSAccessibilityAttributeName)attribute {
	if ([attribute isEqualToString:NSAccessibilityValueAttribute]) {
		[self setAccessibilityValue:value];
		return;
	}
	[super accessibilitySetValue:value forAttribute:attribute];
}

- (BOOL)accessibilityPerformPress {
	if ((_flags & GOOSIE_AX_DISABLED) != 0) return NO;
	switch (_role) {
		case GOOSIE_AX_BUTTON:
		case GOOSIE_AX_LINK:
		case GOOSIE_AX_TEXT_FIELD:
		case GOOSIE_AX_TAB:
		case GOOSIE_AX_CHECKBOX:
		case GOOSIE_AX_RADIO:
		case GOOSIE_AX_SWITCH:
			goosieAXPress((GoosieContentView *)_view, _frame);
			return YES;
		default:
			return NO;
	}
}

- (BOOL)isAccessibilityFocused { return (_flags & GOOSIE_AX_FOCUSED) != 0; }

- (void)setAccessibilityValue:(id)value {
	if (_role == GOOSIE_AX_TEXT_FIELD) {
		goosieAXSetValue((GoosieContentView *)_view, _frame, value,
		    (_flags & GOOSIE_AX_ADDRESS_BAR) != 0);
	}
}

- (BOOL)isAccessibilityElement { return YES; }

- (NSArray *)accessibilityChildren {
	return _children ? _children : @[];
}

@end

// GoosieContentView is the window's only view and the only thing in the shim that
// sees input. It is layer-backed rather than drawRect: - because the frame path hands
// over finished pixels, and a view that redrew them through CoreGraphics would be a
// second rasterizer on the machine.
@interface GoosieContentView : NSView <NSTextInputClient>
// The owner is C memory the view does not own and must not retain: it is the window
// the shim handed out, reachable only so an input handler can push an event. See
// GoosieClose for why nothing here is ever freed.
- (void *)goosieOwner;
- (void)setGoosieOwner:(void *)owner;
- (void)setIMEEnabled:(BOOL)on;
- (void)setAccessibilityTree:(GoosieAxSnapshot *)snap;
@end

@interface GoosieWindowDelegate : NSObject <NSWindowDelegate>
@end

@interface GoosieAppDelegate : NSObject <NSApplicationDelegate>
- (void)registerWindow:(GoosieWindow *)gw;
- (void)unregisterWindow:(GoosieWindow *)gw;
- (void)quitAll;
- (int)appQuit;
@end

struct GoosieWindow {
	// The AppKit objects. Retained for the process: releasing an NSWindow needs the
	// main thread and a run loop that is still turning, and a Go program that has
	// stopped [NSApp run] has neither. See GoosieClose.
	NSWindow *window;
	GoosieContentView *view;
	GoosieWindowDelegate *winDel;
	GoosieAppDelegate *appDel;
	CVDisplayLinkRef link;

	pthread_mutex_t mu;
	// Serialize presentation and protect each slot's complete-frame version.
	pthread_mutex_t presentMu;
	pthread_cond_t cv;
	GoosieAxSnapshot *axPending;
	int axScheduled;
	GoosieEvent queue[kGoosieEventQueue];
	int head;
	int count;
	GoosieEvent imeHold[kGoosieIMEHold];
	int imeHoldCount;
	int imeHoldActive;
	int prevModFlags;
	int modDown[8];
	// quit is set by a close or a window-closed callback and is what releases a
	// blocked GoosieNextEvent. Every commit block checks it before touching gw.
	int quit;

	// The pixel surfaces. surf[i] is C memory, sw/sh[i] its dimensions, ss[i] its stride,
	// cap[i] its allocation, busy[i] whether Core Animation still owes it a release callback.
	unsigned char *surf[kGoosieSurfaceSlots];
	int sw[kGoosieSurfaceSlots];
	int sh[kGoosieSurfaceSlots];
	int ss[kGoosieSurfaceSlots];
	uint64_t surfVersion[kGoosieSurfaceSlots];
	// pendingDamage is the bounding rect of all committed pixel changes since a
	// slot's surfVersion. It lets a retired ring slot catch up with changed pixels
	// only; a dropped present still invalidates every slot and forces a full upload.
	int pendingDamage[kGoosieSurfaceSlots][4];
	int pendingDamageValid[kGoosieSurfaceSlots];
	size_t cap[kGoosieSurfaceSlots];
	int busy[kGoosieSurfaceSlots];
	uint64_t contentVersion;
	int lastW;
	int lastH;
	int lastStride;
	// need_full says the next successful present has to upload the whole surface rather
	// than its own damage list, because what a slot holds no longer matches what the
	// frame path composed. It starts set - a freshly malloc'd surface is garbage - and is
	// set by a dropped present, whose pixels never reached the screen.
	int need_full;
	int front;

	// The device-pixel geometry and scale, readable from any thread.
	_Atomic int devW;
	_Atomic int devH;
	_Atomic double scale;

	_Atomic int queued;
	_Atomic int dropped;
	_Atomic int commits;
	_Atomic int vsyncs;
	_Atomic int shedVsyncs;
};

// ---------------------------------------------------------------------------
// time and the event queue
// ---------------------------------------------------------------------------

static long long nowNs(void) {
	struct timespec ts;
	clock_gettime(CLOCK_MONOTONIC_RAW, &ts);
	return (long long)ts.tv_sec * 1000000000LL + ts.tv_nsec;
}

// push queues one event and wakes the pump. It runs on the CVDisplayLink thread, on
// AppKit's main thread, and on neither: none of those may block on a Go goroutine
// that has stopped reading, so a full ring sheds a tick rather than waiting and
// reports the shed through the counters.
//
// Real input is never shed while a tick is available to shed instead. A dropped vsync
// costs one skipped frame; a dropped scroll delta leaves the document at an offset the
// user did not scroll to, which is a wrong answer rather than a late one. So when the
// ring is full and a tick is the oldest thing in it, the tick gives up its slot.
static void push(GoosieWindow *gw, GoosieEvent ev) {
	pthread_mutex_lock(&gw->mu);
	if (gw->quit) {
		pthread_mutex_unlock(&gw->mu);
		return;
	}
	if (ev.kind == GOOSIE_EV_IME && gw->imeHoldActive) {
		if (gw->imeHoldCount < kGoosieIMEHold) {
			gw->imeHold[gw->imeHoldCount++] = ev;
		}
		pthread_mutex_unlock(&gw->mu);
		return;
	}
	if (gw->count >= kGoosieEventQueue) {
		// queue[head] is the oldest event, and a ring this deep has been filling for at
		// least eight frames of nobody reading. Evicting its oldest tick is the only
		// eviction that keeps input intact; a ring full of input is one that deserves to
		// lose this event instead.
		if (ev.kind != GOOSIE_EV_VSYNC && gw->queue[gw->head].kind == GOOSIE_EV_VSYNC) {
			gw->head = (gw->head + 1) % kGoosieEventQueue;
			gw->count--;
			atomic_fetch_add(&gw->shedVsyncs, 1);
		} else {
			pthread_mutex_unlock(&gw->mu);
			if (ev.kind == GOOSIE_EV_VSYNC) atomic_fetch_add(&gw->shedVsyncs, 1);
			return;
		}
	}
	int tail = (gw->head + gw->count) % kGoosieEventQueue;
	gw->queue[tail] = ev;
	gw->count++;
	pthread_cond_signal(&gw->cv);
	pthread_mutex_unlock(&gw->mu);
}

static void pushQuit(GoosieWindow *gw) {
	pthread_mutex_lock(&gw->mu);
	gw->quit = 1;
	pthread_cond_broadcast(&gw->cv);
	pthread_mutex_unlock(&gw->mu);
}

static void imeHoldBegin(GoosieWindow *gw) {
	pthread_mutex_lock(&gw->mu);
	gw->imeHoldActive = 1;
	gw->imeHoldCount = 0;
	pthread_mutex_unlock(&gw->mu);
}

static int imeHoldTake(GoosieWindow *gw, GoosieEvent *held) {
	pthread_mutex_lock(&gw->mu);
	int n = gw->imeHoldCount;
	for (int i = 0; i < n; i++) held[i] = gw->imeHold[i];
	gw->imeHoldCount = 0;
	gw->imeHoldActive = 0;
	pthread_mutex_unlock(&gw->mu);
	return n;
}

// ---------------------------------------------------------------------------
// the display link
// ---------------------------------------------------------------------------

// onVsync runs on a CoreVideo thread at the panel's refresh rate. It does nothing
// but stamp a tick and hand it to the queue, which is the whole reason vsync is an
// event rather than a callback: the UI thread's one input source stays the channel.
static CVReturn onVsync(CVDisplayLinkRef link, const CVTimeStamp *now,
			const CVTimeStamp *outputTime, CVOptionFlags flagsIn,
			CVOptionFlags *flagsOut, void *info) {
	GoosieWindow *gw = (GoosieWindow *)info;
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_VSYNC;
	ev.scale = atomic_load(&gw->scale);
	ev.at_ns = nowNs();
	atomic_fetch_add(&gw->vsyncs, 1);
	(void)link;
	(void)now;
	(void)outputTime;
	(void)flagsIn;
	(void)flagsOut;
	push(gw, ev);
	return kCVReturnSuccess;
}

#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"

static int startDisplayLink(GoosieWindow *gw) {
	CVDisplayLinkRef link = NULL;
	if (CVDisplayLinkCreateWithCGDisplay(CGMainDisplayID(), &link) != kCVReturnSuccess || link == NULL) {
		// No display link means no ticks, which means a window that never redraws. That
		// is a machine property a caller has to be able to see, so it is reported through
		// GoosieWindowCreate's failure rather than by a window that quietly sits there.
		return 0;
	}
	if (CVDisplayLinkSetOutputCallback(link, onVsync, gw) != kCVReturnSuccess) {
		CVDisplayLinkRelease(link);
		return 0;
	}
	if (CVDisplayLinkStart(link) != kCVReturnSuccess) {
		CVDisplayLinkRelease(link);
		return 0;
	}
	gw->link = link;
	return 1;
}

static void stopDisplayLink(GoosieWindow *gw) {
	if (gw->link == NULL) return;
	CVDisplayLinkStop(gw->link);
	CVDisplayLinkRelease(gw->link);
	gw->link = NULL;
}

#pragma clang diagnostic pop

// ---------------------------------------------------------------------------
// the view and the delegates
// ---------------------------------------------------------------------------

// deviceScale is the ratio the view's geometry has to be multiplied by. It is read
// from the window rather than from a cached value because a window can move to a
// display with another ratio between two events.
static double viewScale(GoosieContentView *v) {
	NSWindow *w = v.window;
	return w ? w.backingScaleFactor : 1.0;
}

static int deviceWidth(GoosieContentView *v) {
	return (int)(v.bounds.size.width * viewScale(v) + 0.5);
}

static int deviceHeight(GoosieContentView *v) {
	return (int)(v.bounds.size.height * viewScale(v) + 0.5);
}

// goosieAXPress sends an AXPress through the same pointer queue the window's
// mouse handler uses. Coordinates are in the flipped content view and converted
// to device pixels here, so toolbar and document hit testing share one path.
static void goosieAXPress(GoosieContentView *view, NSRect rect) {
	GoosieWindow *gw = (GoosieWindow *)[view goosieOwner];
	if (!gw || NSIsEmptyRect(rect)) return;
	double scale = viewScale(view);
	NSPoint center = NSMakePoint(NSMidX(rect), NSMidY(rect));
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_POINTER;
	ev.px = (int)(center.x * scale + 0.5);
	ev.py = (int)(center.y * scale + 0.5);
	ev.button = 1;
	ev.scale = scale;
	ev.at_ns = nowNs();
	ev.action = GOOSIE_POINTER_PRESS;
	push(gw, ev);
	ev.action = GOOSIE_POINTER_RELEASE;
	ev.at_ns = nowNs();
	push(gw, ev);
}

// goosieAXSetValue transports a text-field AXValue write to the Go input pump.
// A bounded payload keeps the native event ring fixed-size and never retains a
// pointer owned by AppKit or an accessibility client.
static void goosieAXSetValue(GoosieContentView *view, NSRect rect, id value, BOOL addressField) {
	GoosieWindow *gw = (GoosieWindow *)[view goosieOwner];
	if (!gw || NSIsEmptyRect(rect)) return;
	if ([value isKindOfClass:[NSAttributedString class]]) value = [value string];
	if (![value isKindOfClass:[NSString class]]) return;
	const char *utf8 = [(NSString *)value UTF8String];
	size_t n = strlen(utf8);
	if (n >= GOOSIE_EVENT_TEXT_MAX) return;
	double scale = viewScale(view);
	NSPoint center = NSMakePoint(NSMidX(rect), NSMidY(rect));
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_AX_SET_VALUE;
	ev.ax_target = addressField ? GOOSIE_AX_TARGET_ADDRESS : GOOSIE_AX_TARGET_CONTENT;
	ev.px = (int)(center.x * scale + 0.5);
	ev.py = (int)(center.y * scale + 0.5);
	ev.scale = scale;
	ev.at_ns = nowNs();
	memcpy(ev.text, utf8, n);
	ev.text[n] = 0;
	push(gw, ev);
}

static void sendResize(GoosieContentView *v) {
	GoosieWindow *gw = (GoosieWindow *)[v goosieOwner];
	if (!gw) return;
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_RESIZE;
	ev.w = deviceWidth(v);
	ev.h = deviceHeight(v);
	ev.scale = viewScale(v);
	ev.at_ns = nowNs();
	atomic_store(&gw->devW, ev.w);
	atomic_store(&gw->devH, ev.h);
	atomic_store(&gw->scale, ev.scale);
	push(gw, ev);
}

// pushIME queues one composition event. The text rides a fixed buffer,
// so a longer composition is cut at a UTF-8 boundary rather than handed to Go as
// a partial rune.
static void pushIME(GoosieWindow *gw, int action, NSString *text) {
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_IME;
	ev.ime = action;
	const char *utf8 = [text UTF8String];
	size_t n = strlen(utf8);
	if (n > sizeof(ev.text) - 1) n = sizeof(ev.text) - 1;
	while (n > 0) {
		unsigned char b = (unsigned char)utf8[n - 1];
		if ((b & 0xC0) == 0x80) { n--; continue; }
		if ((b & 0x80) != 0) n--;  // lead byte whose continuation bytes were cut
		break;
	}
	memcpy(ev.text, utf8, n);
	ev.text[n] = 0;
	ev.at_ns = nowNs();
	push(gw, ev);
}

static void pushModifierKey(GoosieWindow *gw, GoosieContentView *v, int keyCode, int action, int mods) {
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_KEY;
	ev.action = action;
	ev.scale = viewScale(v);
	ev.at_ns = nowNs();
	ev.mods = mods;
	ev.keycode = keyCode;
	push(gw, ev);
}

@implementation GoosieContentView {
	GoosieWindow *_ownerRef;
	// _imeEnabled routes printable key events through NSTextInputClient so an
	// input method can compose. _imeMarked mirrors the client-side marked state
	// the input context queries back.
	BOOL _imeEnabled;
	BOOL _imeMarked;
	// _axElements is the tree the accessibility snapshot built, or nil for none.
	NSArray *_axElements;
	// Stable identifiers keep assistive clients' element references valid across
	// value, focus, and layout updates that republish the same logical controls.
	NSMutableDictionary *_axElementsByIdentifier;
}

// isFlipped puts the view's y axis top-down like the frame path's, so an event's
// position is a device-pixel offset from the surface's top-left with no flip in the
// Go code that reads it.
- (BOOL)isFlipped { return YES; }
- (BOOL)wantsUpdateLayer { return YES; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)isOpaque { return YES; }

- (void *)goosieOwner { return (void *)_ownerRef; }
- (void)setGoosieOwner:(void *)owner { _ownerRef = (GoosieWindow *)owner; }

- (void)setIMEEnabled:(BOOL)on {
	if (_imeEnabled == on) return;
	_imeEnabled = on;
	// Turning the context off mid-composition cancels it: the Go side's focus is
	// gone, so a preview that kept composing would land in a control nobody sees.
	if (!on && _imeMarked) {
		_imeMarked = NO;
		GoosieWindow *gw = (GoosieWindow *)[self goosieOwner];
		if (gw) pushIME(gw, GOOSIE_IME_MARKED, @"");
	}
}

- (void)setFrameSize:(NSSize)newSize {
	[super setFrameSize:newSize];
	sendResize(self);
}

- (void)viewDidChangeBackingProperties {
	[super viewDidChangeBackingProperties];
	// A window moved to a display with another ratio changes the meaning of every
	// delta and every rect, so the frame path has to be told in the same breath.
	sendResize(self);
}

// scrollWheel: delivers device-pixel deltas. A precise (trackpad) scroll is already
// in points and scales 1:1; a legacy wheel delta is in lines, and multiplying by a
// fixed pitch is the same thing every other toolkit does rather than a guess at
// macOS's own acceleration curve.
//
// momentumPhase is deliberately not read. AppKit keeps reporting decaying deltas in
// scrollingDeltaY through a fling, and M1 applies a delta straight to the scroll offset
// without its own kinetic model, so a flick already travels the distance the gesture
// carried. What the phase would buy is the ability to tell a finger on the glass from a
// released fling - which matters as soon as something wants to interrupt momentum, and
// belongs on surface.Event rather than being half-expressed here and dropped.
- (void)scrollWheel:(NSEvent *)e {
	GoosieWindow *gw = (GoosieWindow *)[self goosieOwner];
	if (!gw) return;
	double s = viewScale(self);
	double factor = e.hasPreciseScrollingDeltas ? s : s * 10.0;
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_SCROLL;
	ev.dx = (int)(e.scrollingDeltaX * factor);
	ev.dy = (int)(e.scrollingDeltaY * factor);
	// The view is flipped, so this is a top-down device-pixel offset like a
	// pointer position: chrome routes tab-strip scrolls by it.
	NSPoint p = [self convertPoint:e.locationInWindow fromView:nil];
	ev.px = (int)(p.x * s);
	ev.py = (int)(p.y * s);
	ev.scale = s;
	ev.at_ns = nowNs();
	if (ev.dx == 0 && ev.dy == 0) return;
	push(gw, ev);
}

- (void)sendPointer:(NSEvent *)e action:(int)action {
	GoosieWindow *gw = (GoosieWindow *)[self goosieOwner];
	if (!gw) return;
	NSPoint p = [self convertPoint:e.locationInWindow fromView:nil];
	double s = viewScale(self);
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_POINTER;
	ev.px = (int)(p.x * s);
	ev.py = (int)(p.y * s);
	ev.action = action;
	ev.scale = s;
	ev.at_ns = nowNs();
	switch (e.buttonNumber) {
		case 0: ev.button = 1; break;  // left
		case 1: ev.button = 3; break;  // right
		case 2: ev.button = 2; break;  // middle
		default: ev.button = 0; break;
	}
	push(gw, ev);
}

- (void)mouseDown:(NSEvent *)e { [self sendPointer:e action:GOOSIE_POINTER_PRESS]; }
- (void)mouseUp:(NSEvent *)e { [self sendPointer:e action:GOOSIE_POINTER_RELEASE]; }
- (void)mouseDragged:(NSEvent *)e { [self sendPointer:e action:GOOSIE_POINTER_MOTION]; }
- (void)rightMouseDown:(NSEvent *)e { [self sendPointer:e action:GOOSIE_POINTER_PRESS]; }
- (void)rightMouseUp:(NSEvent *)e { [self sendPointer:e action:GOOSIE_POINTER_RELEASE]; }
- (void)otherMouseDown:(NSEvent *)e { [self sendPointer:e action:GOOSIE_POINTER_PRESS]; }
- (void)otherMouseUp:(NSEvent *)e { [self sendPointer:e action:GOOSIE_POINTER_RELEASE]; }
- (void)mouseMoved:(NSEvent *)e { [self sendPointer:e action:GOOSIE_POINTER_MOTION]; }

- (void)sendKey:(NSEvent *)e action:(int)action {
	GoosieWindow *gw = (GoosieWindow *)[self goosieOwner];
	if (!gw) return;
	GoosieEvent ev;
	memset(&ev, 0, sizeof(ev));
	ev.kind = GOOSIE_EV_KEY;
	ev.action = action;
	ev.scale = viewScale(self);
	ev.at_ns = nowNs();
	ev.mods = (int)e.modifierFlags;
	ev.keycode = (int)e.keyCode;
	ev.is_repeat = e.isARepeat ? 1 : 0;
	// Map special keys by keyCode first; these produce no useful character.
	switch (e.keyCode) {
		case 126: ev.key = GOOSIE_KEY_UP; push(gw, ev); return;
		case 125: ev.key = GOOSIE_KEY_DOWN; push(gw, ev); return;
		case 123: ev.key = GOOSIE_KEY_LEFT; push(gw, ev); return;
		case 124: ev.key = GOOSIE_KEY_RIGHT; push(gw, ev); return;
		case 115: ev.key = GOOSIE_KEY_HOME; push(gw, ev); return;
		case 119: ev.key = GOOSIE_KEY_END; push(gw, ev); return;
		case 116: ev.key = GOOSIE_KEY_PAGE_UP; push(gw, ev); return;
		case 121: ev.key = GOOSIE_KEY_PAGE_DOWN; push(gw, ev); return;
	}
	// With the input context on, printable presses go through NSTextInputClient
	// first so an IME can compose them. handleEvent returns NO for keys it does
	// not want - those fall through to the raw path below, unchanged. Releases
	// never go through the input context: the IME saw the press already and
	// must not receive the same key twice.
	if (action == GOOSIE_KEY_PRESS && _imeEnabled && !(e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl))) {
		GoosieEvent held[kGoosieIMEHold];
		imeHoldBegin(gw);
		if ([[self inputContext] handleEvent:e]) {
			int n = imeHoldTake(gw, held);
			ev.ime_handled = 1;
			push(gw, ev);
			for (int i = 0; i < n; i++) push(gw, held[i]);
			return;
		}
		int n = imeHoldTake(gw, held);
		for (int i = 0; i < n; i++) push(gw, held[i]);
	}
	// charactersIgnoringModifiers strips Cmd/Ctrl but keeps Option (dead keys,
	// compose sequences). Control+letter yields a control code (1-26); convert
	// back to the base lowercase letter so the Go handler sees the letter with
	// ModControl rather than a bare control code.
	NSString *chars = [e charactersIgnoringModifiers];
	if (chars.length > 0) {
		unichar c = [chars characterAtIndex:0];
		if ((ev.mods & GOOSIE_MOD_CONTROL) && c < 0x20 && c >= 1) {
			c = 'a' + (c - 1) % 26;
		}
		// Take the first whole UTF-16 scalar, never a lone surrogate: Go's rune
		// conversion would turn one into U+FFFD and corrupt the edit. A lone
		// surrogate leaves key 0, which the Go side treats as a control key.
		if (c >= 0xD800 && c <= 0xDBFF && chars.length > 1) {
			unichar lo = [chars characterAtIndex:1];
			if (lo >= 0xDC00 && lo <= 0xDFFF) {
				ev.key = (int)(0x10000 + ((c - 0xD800) << 10) + (lo - 0xDC00));
			}
		} else if (c < 0xD800 || c > 0xDFFF) {
			ev.key = (int)c;
		}
	}
	push(gw, ev);
}

- (void)keyDown:(NSEvent *)e { [self sendKey:e action:GOOSIE_KEY_PRESS]; }
- (void)keyUp:(NSEvent *)e { [self sendKey:e action:GOOSIE_KEY_RELEASE]; }

// flagsChanged is how AppKit reports a modifier key on its own: no keyDown
// follows a Shift or Command press. The event's keyCode names the physical
// key, and the low device-specific bits of modifierFlags say which side is
// down, so a transition is a press or a release of that one key. When no
// device bit moved, the stored per-key state toggles instead.
- (void)flagsChanged:(NSEvent *)e {
	GoosieWindow *gw = (GoosieWindow *)[self goosieOwner];
	if (!gw) return;
	static const int kKeyCodes[8] = {56, 60, 59, 62, 58, 61, 55, 54};
	static const int kDevMasks[8] = {0x0002, 0x0004, 0x0001, 0x2000, 0x0020, 0x0040, 0x0008, 0x0010};
	int cur = (int)e.modifierFlags;
	int kc = (int)e.keyCode;
	BOOL handled = NO;
	BOOL anyTransition = NO;
	for (int i = 0; i < 8; i++) {
		BOOL was = (gw->prevModFlags & kDevMasks[i]) != 0;
		BOOL now = (cur & kDevMasks[i]) != 0;
		if (was == now) continue;
		anyTransition = YES;
		gw->modDown[i] = now ? 1 : 0;
		pushModifierKey(gw, self, kKeyCodes[i], now ? GOOSIE_KEY_PRESS : GOOSIE_KEY_RELEASE, cur);
		if (kKeyCodes[i] == kc) handled = YES;
	}
	gw->prevModFlags = cur;
	if (handled || anyTransition) return;
	for (int i = 0; i < 8; i++) {
		if (kKeyCodes[i] != kc) continue;
		int now = !gw->modDown[i];
		gw->modDown[i] = now;
		pushModifierKey(gw, self, kc, now ? GOOSIE_KEY_PRESS : GOOSIE_KEY_RELEASE, cur);
		break;
	}
}

// NSTextInputClient is the input method's view of this window. It carries no text
// state of its own: insertions and marked-text updates are pushed to Go as EvIME
// events and the engine holds the composing string, because the caret and the value
// live in the document, not in AppKit.
- (void)insertText:(id)string replacementRange:(NSRange)replacementRange {
	NSString *text = [string isKindOfClass:[NSAttributedString class]] ? [string string] : (NSString *)string;
	GoosieWindow *gw = (GoosieWindow *)[self goosieOwner];
	_imeMarked = NO;
	if (gw) pushIME(gw, GOOSIE_IME_COMMIT, text);
}

- (void)setMarkedText:(id)string selectedRange:(NSRange)selRange replacementRange:(NSRange)replacementRange {
	NSString *text = [string isKindOfClass:[NSAttributedString class]] ? [string string] : (NSString *)string;
	if (!text) text = @"";
	GoosieWindow *gw = (GoosieWindow *)[self goosieOwner];
	_imeMarked = text.length > 0;
	if (gw) pushIME(gw, GOOSIE_IME_MARKED, text);
}

- (void)unmarkText {
	GoosieWindow *gw = (GoosieWindow *)[self goosieOwner];
	_imeMarked = NO;
	if (gw) pushIME(gw, GOOSIE_IME_MARKED, @"");
}

- (BOOL)hasMarkedText { return _imeMarked; }

- (NSRange)markedRange { return _imeMarked ? NSMakeRange(0, 1) : NSMakeRange(NSNotFound, 0); }

- (NSRange)selectedRange { return NSMakeRange(0, 0); }

- (NSArray *)validAttributesForMarkedText { return @[]; }

- (NSAttributedString *)attributedSubstringForProposedRange:(NSRange)range actualRange:(NSRangePointer)actualRange {
	return nil;
}

- (NSUInteger)characterIndexForPoint:(NSPoint)point { return 0; }

- (NSRect)firstRectForCharacterRange:(NSRange)range actualRange:(NSRangePointer)actualRange {
	// The candidate window anchors at the view, not at the caret: reporting the
	// view's frame keeps the panel near the input, which is the part a v2 without a
	// text-run-to-caret mapping can honestly answer.
	NSRect r = [self convertRect:self.bounds toView:nil];
	return [[self window] convertRectToScreen:r];
}

// accessibilityChildren is how the published tree hangs off the window: the view
// has no subviews of its own, so the override is the whole story - what AX sees
// under this view is the elements built from the last snapshot, in document order.
- (NSArray *)accessibilityChildren { return _axElements; }

- (BOOL)isAccessibilityElement { return NO; }

// axElementsFromSnapshot builds one element per node, depth first. The walk reads
// only the snapshot's own array - children and siblings are indices - and is
// bounded by the depth cap and by the sibling count against n, so a malformed
// snapshot (a cycle among the indices, a child pointing outside the array) costs a
// short walk instead of a hang. Strings become NSStrings here, which is what lets
// the snapshot itself be freed the moment this method returns.
- (NSArray *)axElementsFromSnapshot:(GoosieAxSnapshot *)snap
	                          index:(int)i
	                          depth:(int)depth
	                           seen:(NSMutableSet *)seen
	                           next:(NSMutableDictionary *)next {
	NSMutableArray *out = [NSMutableArray array];
	int count = 0;
	for (int c = i; c >= 0 && c < snap->n && count < snap->n; c = snap->nodes[c].next_sibling, count++) {
		GoosieAxNode *n = &snap->nodes[c];
		NSArray *kids = nil;
		if (depth < 64 && n->first_child >= 0 && n->first_child < snap->n) {
			kids = [self axElementsFromSnapshot:snap index:n->first_child depth:depth + 1
			                                  seen:seen next:next];
		}
		NSString *identifier = (n->identifier && n->identifier[0]) ? [NSString stringWithUTF8String:n->identifier] : nil;
		NSString *href = (n->href && n->href[0]) ? [NSString stringWithUTF8String:n->href] : nil;
		NSString *label = n->label ? [NSString stringWithUTF8String:n->label] : @"";
		NSString *value = n->value ? [NSString stringWithUTF8String:n->value] : @"";
		NSRect frame = NSMakeRect(n->x0, n->y0, n->x1 - n->x0, n->y1 - n->y0);
		BOOL stable = identifier.length > 0 && ![seen containsObject:identifier];
		if (stable) [seen addObject:identifier];
		GoosieAxElement *el = stable ? [_axElementsByIdentifier objectForKey:identifier] : nil;
		BOOL created = el == nil;
		if (created) {
			el = [[GoosieAxElement alloc] initWithRole:n->role identifier:identifier flags:n->flags
			                                  label:label value:value href:href frame:frame
			                                   view:self children:kids];
		} else {
			[el updateWithRole:n->role flags:n->flags label:label value:value href:href
			            frame:frame view:self children:kids];
		}
		[el updateWithAxProps:n];
		if (stable) [next setObject:el forKey:identifier];
		[out addObject:el];
		if (created) [el release];
	}
	return out;
}

// setAccessibilityTree installs the published tree and tells assistive clients the
// layout changed. It runs on AppKit's main queue; the hierarchy and stable-ID map
// are swapped after the snapshot has been traversed, then the copied C snapshot is
// freed.
- (void)setAccessibilityTree:(GoosieAxSnapshot *)snap {
	if (!_axElementsByIdentifier) _axElementsByIdentifier = [[NSMutableDictionary alloc] init];
	NSMutableDictionary *next = [NSMutableDictionary dictionary];
	NSMutableSet *seen = [NSMutableSet set];
	NSArray *fresh = snap && snap->n > 0
	    ? [self axElementsFromSnapshot:snap index:0 depth:0 seen:seen next:next] : nil;
	NSArray *old = _axElements;
	BOOL changed = fresh != nil || old != nil;
	_axElements = [fresh retain];
	[old release];
	NSMutableDictionary *oldByIdentifier = _axElementsByIdentifier;
	_axElementsByIdentifier = [next retain];
	[oldByIdentifier release];
	GoosieAxSnapshotFree(snap);
	if (changed) {
		NSAccessibilityPostNotification(self, NSAccessibilityLayoutChangedNotification);
	}
}

@end

@implementation GoosieWindowDelegate {
	GoosieWindow *_gw;
}

- (instancetype)initWithWindow:(GoosieWindow *)gw {
	if ((self = [super init])) _gw = gw;
	return self;
}

- (BOOL)windowShouldClose:(id)sender {
	// The close button is a request to stop drawing, not to free the window: the pump
	// learns from pushQuit that there will be no more events.
	pushQuit(_gw);
	return YES;
}

- (void)windowWillClose:(NSNotification *)note {
	pushQuit(_gw);
	[_gw->appDel unregisterWindow:_gw];
}

@end

// One shared delegate owns every window. The registry and _appQuit are confined
// to the main thread: register (create, via the trampoline), unregister
// (windowWillClose:), quitAll (terminate:) and appQuit reads (GoosieAppRun) all
// happen there, so no lock, atomic, or C static is needed for them.
@implementation GoosieAppDelegate {
	GoosieWindow **_windows;
	int _count;
	int _cap;
	int _appQuit;
}

- (instancetype)init {
	if ((self = [super init])) {
		_windows = NULL;
		_count = 0;
		_cap = 0;
		_appQuit = 0;
	}
	return self;
}

- (void)registerWindow:(GoosieWindow *)gw {
	if (!gw) return;
	for (int i = 0; i < _count; i++) {
		if (_windows[i] == gw) return;  // idempotent
	}
	if (_count == _cap) {
		int newCap = _cap ? _cap * 2 : 4;
		GoosieWindow **grown = (GoosieWindow **)realloc(_windows, sizeof(GoosieWindow *) * newCap);
		if (!grown) return;  // OOM: window still draws; quitAll may miss it (rare, fatal-ish)
		_windows = grown;
		_cap = newCap;
	}
	_windows[_count++] = gw;
}

- (void)unregisterWindow:(GoosieWindow *)gw {
	if (!gw) return;
	int found = 0;
	for (int i = 0; i < _count; i++) {
		if (_windows[i] == gw) {
			_windows[i] = _windows[_count - 1];
			_count--;
			found = 1;
			break;
		}
	}
	// Only a real removal that empties the registry quits the app: a failed
	// create's windowWillClose: (gw never registered) must not quit a live app.
	if (found && _count == 0) _appQuit = 1;
}

- (void)quitAll {
	for (int i = 0; i < _count; i++) pushQuit(_windows[i]);
	_appQuit = 1;
}

- (int)appQuit { return _appQuit; }

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender { return YES; }

- (void)applicationWillFinishLaunching:(NSNotification *)notification {
	// A menu bar with a working Quit item, because ⌘Q is how a person stops a GUI
	// program and an app with no menu has no key equivalent to answer it with.
	NSMenu *bar = [[NSMenu alloc] init];
	NSMenuItem *item = [bar addItemWithTitle:@"Goosie" action:NULL keyEquivalent:@""];
	NSMenu *appMenu = [[NSMenu alloc] init];
	[appMenu addItemWithTitle:@"Quit Goosie"
                       action:@selector(terminate:)
                keyEquivalent:@"q"];
	[item setSubmenu:appMenu];
	[NSApp setMainMenu:bar];
	[appMenu release];
	[bar release];
}

- (void)applicationWillTerminate:(NSNotification *)notification {
	[self quitAll];
}

@end

// ---------------------------------------------------------------------------
// presentation
// ---------------------------------------------------------------------------

// GoosieRetire is what ties one Core Animation image back to the surface it came
// from. It is C memory holding a C pointer, which is the whole point: the release
// callback runs on a CoreGraphics thread, and nothing reachable from it may be a Go
// object.
typedef struct {
	GoosieWindow *gw;
	int slot;
} GoosieRetire;

static void retireProvider(void *info, const void *data, size_t size) {
	GoosieRetire *r = (GoosieRetire *)info;
	(void)data;
	(void)size;
	if (!r) return;
	GoosieWindow *gw = r->gw;
	pthread_mutex_lock(&gw->mu);
	if (r->slot >= 0 && r->slot < kGoosieSurfaceSlots) gw->busy[r->slot] = 0;
	pthread_mutex_unlock(&gw->mu);
	free(r);
}

static NSCursor *cursorFor(int shape) {
	switch (shape) {
		case GOOSIE_CURSOR_POINTER: return [NSCursor pointingHandCursor];
		case GOOSIE_CURSOR_TEXT: return [NSCursor IBeamCursor];
		case GOOSIE_CURSOR_GRAB: return [NSCursor openHandCursor];
		default: return [NSCursor arrowCursor];
	}
}

// commitSurface is the only place this file touches Core Animation, and it runs on
// the main thread. The transaction disables implicit actions for one reason: a layer
// whose contents animate between two frames interpolates the browser's scroll, which
// looks like smooth motion and measures like a display that is always one frame
// behind.
static void commitSurface(GoosieWindow *gw, int slot, int w, int h, int stride) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gw->quit) {
			pthread_mutex_lock(&gw->mu);
			gw->busy[slot] = 0;
			pthread_mutex_unlock(&gw->mu);
			return;
		}
		size_t bytes = (size_t)stride * (size_t)h;
		GoosieRetire *r = (GoosieRetire *)malloc(sizeof(GoosieRetire));
		r->gw = gw;
		r->slot = slot;
		CGDataProviderRef provider =
			CGDataProviderCreateWithData(r, gw->surf[slot], bytes, retireProvider);
		if (!provider) {
			free(r);
			pthread_mutex_lock(&gw->mu);
			gw->busy[slot] = 0;
			gw->need_full = 1;
			pthread_mutex_unlock(&gw->mu);
			return;
		}
		CGColorSpaceRef space = CGColorSpaceCreateDeviceRGB();
		// Byte order 32Big with premultiplied-last is the frame path's own in-memory
		// order: frame.Bitmap writes R, G, B, A at ascending addresses, and Color packs
		// R into the high byte. Nothing is swizzled here.
		CGImageRef image = CGImageCreate(w, h, 8, 32, stride, space,
			kCGBitmapByteOrder32Big | kCGImageAlphaPremultipliedLast, provider,
			NULL, /*shouldInterpolate=*/false, kCGRenderingIntentDefault);
		CGColorSpaceRelease(space);
		CGDataProviderRelease(provider);  // the image retained the provider
		if (!image) {
			pthread_mutex_lock(&gw->mu);
			gw->busy[slot] = 0;
			gw->need_full = 1;
			pthread_mutex_unlock(&gw->mu);
			return;
		}
		[CATransaction begin];
		[CATransaction setDisableActions:YES];
		gw->view.layer.contents = (__bridge id)image;
		[CATransaction commit];
		CGImageRelease(image);
		atomic_fetch_add(&gw->commits, 1);
	});
}

// ---------------------------------------------------------------------------
// the C API
// ---------------------------------------------------------------------------

int GoosieIsMainThread(void) { return pthread_main_np(); }

int GoosieHasDisplay(void) { return CGMainDisplayID() != 0; }

// g_appLoopRunning is 1 while GoosieAppRun is turning the main loop and 0 otherwise.
// It is the one off-main-readable signal in the shim: GoosieWindowCreateOnMain reads
// it to avoid dispatch_sync-ing into a main queue nothing drains once the loop has
// returned (which would hang). Set and cleared only on the main thread. The window
// registry and appQuit stay main-thread-confined ObjC ivars; this is just the loop's
// liveness, which an off-main creator must be able to see.
static _Atomic int g_appLoopRunning = 0;

GoosieWindow *GoosieWindowCreate(const char *title, int w, int h, int *err) {
	if (err) *err = 0;
	if (!pthread_main_np()) {
		if (err) *err = 1;  // not the main thread; AppKit would abort the process
		return NULL;
	}
	if (w <= 0 || h <= 0) {
		if (err) *err = 2;
		return NULL;
	}
	if (!GoosieHasDisplay()) {
		// Checked before AppKit is touched rather than after: a process with no window
		// server reaches this from a goroutine that was asked for a window, and the
		// answer it needs is an error code, not a half-built NSApplication.
		if (err) *err = 4;
		return NULL;
	}
	GoosieWindow *gw = (GoosieWindow *)calloc(1, sizeof(GoosieWindow));
	if (!gw) {
		if (err) *err = 3;
		return NULL;
	}
	pthread_mutex_init(&gw->mu, NULL);
	pthread_mutex_init(&gw->presentMu, NULL);
	pthread_cond_init(&gw->cv, NULL);

	@autoreleasepool {
		NSApplication *app = [NSApplication sharedApplication];
		[app setActivationPolicy:NSApplicationActivationPolicyRegular];
		// One delegate for the whole app: created on the first window, reused by
		// every later one. NSApplication.delegate is assign, so the alloc's +1 is
		// the process-lifetime retain (the shim never frees gw or its delegate).
		GoosieAppDelegate *shared = (GoosieAppDelegate *)[app delegate];
		if (![shared isKindOfClass:[GoosieAppDelegate class]]) {
			shared = [[GoosieAppDelegate alloc] init];
			[app setDelegate:shared];
		}
		gw->appDel = shared;
		if ([shared appQuit]) {
			// The app is already quitting; do not build a window into a dying app.
			free(gw);
			if (err) *err = 6;
			return NULL;
		}

		// w and h are device pixels and a content rect is in points, so the window is
		// built under the ratio its screen reports and corrected once the one it actually
		// landed on is known.
		CGFloat scale = [NSScreen mainScreen] ? [[NSScreen mainScreen] backingScaleFactor] : 1.0;
		if (scale < 1.0) scale = 1.0;
		NSRect content = NSMakeRect(0, 0, (CGFloat)w / scale, (CGFloat)h / scale);
		NSWindow *win = [[NSWindow alloc] initWithContentRect:content
												   styleMask:(NSWindowStyleMaskTitled |
													   NSWindowStyleMaskClosable |
													   NSWindowStyleMaskMiniaturizable |
													   NSWindowStyleMaskResizable)
						     backing:NSBackingStoreBuffered
						       defer:NO];
		if (!win) {
			free(gw);
			if (err) *err = 4;  // no window server for this session
			return NULL;
		}
		[win setReleasedWhenClosed:NO];
		// Retain the handle for the process: GoosieClose orders it out and the
		// file/save panels attach to it. Without this it stayed NULL and both
		// panels bailed with -1 (a latent bug), and close had nothing to order out.
		gw->window = win;
		gw->winDel = [[GoosieWindowDelegate alloc] initWithWindow:gw];
		[win setDelegate:gw->winDel];
		if (title) [win setTitle:[NSString stringWithUTF8String:title]];

		GoosieContentView *view = [[GoosieContentView alloc] initWithFrame:content];
		[view setGoosieOwner:(void *)gw];
		[view setWantsLayer:YES];
		// The frame path owns layer.contents; the default redraw policy clears
		// the layer on cursor/accessibility updates and flashes the window
		// until the next present.
		[view setLayerContentsRedrawPolicy:NSViewLayerContentsRedrawNever];
		[win setContentView:view];
		gw->view = view;
		[view release];  // the window's retain, not ours, is what keeps it alive
		[win setAcceptsMouseMovedEvents:YES];

		// A window's real ratio is the one the screen it ends up on reports, and that is
		// not necessarily the main screen's. Correct the frame once for it, then publish
		// the geometry that follows - and let the frame path learn it the way it learns
		// any other resize, because a buffer sized from what was asked for rather than
		// from what was handed out would be presented as a stretched image.
		CGFloat shown = [win backingScaleFactor];
		if (shown < 1.0) shown = 1.0;
		if (shown != scale) {
			[win setContentSize:NSMakeSize((CGFloat)w / shown, (CGFloat)h / shown)];
		}
		[win center];
		[win makeKeyAndOrderFront:nil];
		[app activateIgnoringOtherApps:YES];

		atomic_store(&gw->scale, shown);
		atomic_store(&gw->devW, deviceWidth(view));
		atomic_store(&gw->devH, deviceHeight(view));

		if (!startDisplayLink(gw)) {
			// The window is on screen and its view holds a pointer to gw, so gw is left
			// allocated rather than freed here: freeing it would be a use-after-free the
			// next click could reach. A create that fails is rare, fatal to the run, and
			// costs one struct and the objects above, which is what GoosieClose's note about
			// teardown already accepts for a window that closes.
			[win close];
			if (err) *err = 5;  // a display, but no display link to pace it with
			return NULL;
		}
		// Register only a fully built window. The failed-create [win close] above
		// fires windowWillClose: -> unregisterWindow:, which is a no-op for a gw
		// that was never registered (and cannot quit a live app).
		[shared registerWindow:gw];
	}
	return gw;
}

GoosieWindow *GoosieWindowCreateOnMain(const char *title, int w, int h, int *err) {
	if (err) *err = 0;
	if (pthread_main_np()) {
		return GoosieWindowCreate(title, w, h, err);
	}
	if (!atomic_load(&g_appLoopRunning)) {
		// The main loop is not turning: a dispatch_sync would never be drained.
		if (err) *err = 6;
		return NULL;
	}
	__block GoosieWindow *result = NULL;
	__block int code = 0;
	dispatch_sync(dispatch_get_main_queue(), ^{
		result = GoosieWindowCreate(title, w, h, &code);
	});
	if (err) *err = code;
	return result;
}

void GoosieAppRun(GoosieWindow *gw) {
	if (!gw) return;
	atomic_store(&g_appLoopRunning, 1);
	@autoreleasepool { [NSApp finishLaunching]; }
	// The loop is turned by hand rather than by -[NSApplication run], for one reason:
	// -run notices -stop: only at the top of an iteration it decides to take, and an app
	// with no pending input sits in a kernel message wait indefinitely. A run that can
	// end when the user moves the mouse is not a run a scripted gate can finish, so the
	// quit flag is checked here on a bounded wait instead. The cost is one wake-up per
	// kGoosieIdlePoll while idle; frame pacing comes from the display link, not from
	// this loop, so nothing about a drawn frame changes.
	//
	// The flag is the shared delegate's app-wide appQuit, not this window's quit:
	// closing one window of several must leave the loop turning for the others. With
	// one window its close empties the registry -> appQuit, exactly as before.
	for (;;) {
		@autoreleasepool {
			if ([gw->appDel appQuit]) break;
			NSEvent *e = [NSApp nextEventMatchingMask:NSEventMaskAny
									untilDate:[NSDate dateWithTimeIntervalSinceNow:kGoosieIdlePoll]
										inMode:NSDefaultRunLoopMode
									   dequeue:YES];
			if (e) [NSApp sendEvent:e];
		}
	}
	// Nothing is coming after this. The loop is how a queued commit reaches the layer
	// and how a resize is noticed, and it has stopped turning, so a pump still waiting
	// in GoosieNextEvent has to be woken rather than left in a condwait nobody will
	// signal. Clear the liveness flag first so a late off-main create returns code 6
	// instead of dispatching into a queue this loop no longer drains.
	atomic_store(&g_appLoopRunning, 0);
	pushQuit(gw);
}

int GoosieNextEvent(GoosieWindow *gw, GoosieEvent *out) {
	if (!gw || !out) return 0;
	pthread_mutex_lock(&gw->mu);
	while (gw->count == 0 && !gw->quit) pthread_cond_wait(&gw->cv, &gw->mu);
	if (gw->count == 0) {
		pthread_mutex_unlock(&gw->mu);
		return 0;
	}
	// Events queued before a close are still delivered: the queue's order is the input's
	// order, and a resize the loop never sees is a buffer the next frame is the wrong
	// size for.
	*out = gw->queue[gw->head];
	gw->head = (gw->head + 1) % kGoosieEventQueue;
	gw->count--;
	pthread_mutex_unlock(&gw->mu);
	return 1;
}

// upload copies the named rects, in surface pixels, out of the caller's buffer and into
// one of the shim's. With no rects it copies the whole surface, which is what a first
// frame or a damage list the composer widened says.
//
// The copy is the point rather than an overhead to apologise for: the frame path hands
// over the same backing store every frame and shifts it in place, so this is the one
// step that makes it impossible for Core Animation to be reading a page while the next
// frame rewrites it.
static void upload(unsigned char *dst, const unsigned char *src, int w, int h, int stride,
			   const int *damage, int n) {
	if (!damage || n <= 0) {
		for (int y = 0; y < h; y++) {
			memcpy(dst + (size_t)y * (size_t)stride, src + (size_t)y * (size_t)stride,
				(size_t)stride);
		}
		return;
	}
	for (int i = 0; i < n; i++) {
		int x0 = damage[4 * i + 0], y0 = damage[4 * i + 1];
		int x1 = damage[4 * i + 2], y1 = damage[4 * i + 3];
		if (x0 < 0) x0 = 0;
		if (y0 < 0) y0 = 0;
		if (x1 > w) x1 = w;
		if (y1 > h) y1 = h;
		if (x1 <= x0 || y1 <= y0) continue;
		size_t bytes = (size_t)(x1 - x0) * 4;
		for (int y = y0; y < y1; y++) {
			size_t off = (size_t)y * (size_t)stride + (size_t)x0 * 4;
			memcpy(dst + off, src + off, bytes);
		}
	}
}

static int clipDamageRect(const int *rect, int w, int h, int out[4]) {
	int x0 = rect[0], y0 = rect[1], x1 = rect[2], y1 = rect[3];
	if (x0 < 0) x0 = 0;
	if (y0 < 0) y0 = 0;
	if (x1 > w) x1 = w;
	if (y1 > h) y1 = h;
	if (x1 <= x0 || y1 <= y0) return 0;
	out[0] = x0; out[1] = y0; out[2] = x1; out[3] = y1;
	return 1;
}

static void includeDamageRect(int bounds[4], int *valid, const int rect[4]) {
	if (!*valid) {
		memcpy(bounds, rect, 4 * sizeof(int));
		*valid = 1;
		return;
	}
	if (rect[0] < bounds[0]) bounds[0] = rect[0];
	if (rect[1] < bounds[1]) bounds[1] = rect[1];
	if (rect[2] > bounds[2]) bounds[2] = rect[2];
	if (rect[3] > bounds[3]) bounds[3] = rect[3];
}

static void accumulateDamage(GoosieWindow *gw, int slot, const int *damage, int n,
							 int w, int h, int stride) {
	if (!gw->surf[slot] || gw->surfVersion[slot] == 0 || gw->sw[slot] != w ||
		gw->sh[slot] != h || gw->ss[slot] != stride || !damage || n <= 0) return;
	for (int i = 0; i < n; i++) {
		int rect[4];
		if (clipDamageRect(damage + 4 * i, w, h, rect)) {
			includeDamageRect(gw->pendingDamage[slot], &gw->pendingDamageValid[slot], rect);
		}
	}
}

// claimSurface returns the index of a surface this present can write into, resizing the
// slot when it does not match, or -1 when every surface is still owed to Core Animation.
// Call it with gw->mu held; it leaves the chosen slot busy, which is what makes copying
// into it outside the lock safe: nothing else writes a busy surface, and a busy
// surface's allocation cannot change while it is busy.
//
// *fresh comes back 1 when the chosen slot is not the one the last commit used at the
// same size - a new allocation, or a surface that was resized - which is the case where
// its contents cannot be trusted as a base for a partial upload.
static int claimSurface(GoosieWindow *gw, int w, int h, int stride, int *fresh) {
	size_t need = (size_t)stride * (size_t)h;
	for (int i = 0; i < kGoosieSurfaceSlots; i++) {
		if (!gw->busy[i] && gw->surf[i] && gw->sw[i] == w && gw->sh[i] == h && gw->ss[i] == stride) {
			gw->busy[i] = 1;
			*fresh = 0;
			return i;
		}
	}
	for (int i = 0; i < kGoosieSurfaceSlots; i++) {
		if (gw->busy[i]) continue;
		if (gw->cap[i] < need) {
			free(gw->surf[i]);
			gw->surf[i] = (unsigned char *)malloc(need);
			gw->cap[i] = gw->surf[i] ? need : 0;
			gw->surfVersion[i] = 0;
			gw->pendingDamageValid[i] = 0;
		}
		if (!gw->surf[i]) continue;
		gw->sw[i] = w;
		gw->sh[i] = h;
		gw->ss[i] = stride;
		gw->busy[i] = 1;
		*fresh = 1;
		return i;
	}
	*fresh = 0;
	return -1;
}

int GoosiePresent(GoosieWindow *gw, const unsigned char *pixels, int w, int h,
			  int stride, const int *damage, int n) {
	if (!gw || !pixels || w <= 0 || h <= 0 || stride < w * 4) return GOOSIE_CLOSED;

	pthread_mutex_lock(&gw->presentMu);
	pthread_mutex_lock(&gw->mu);
	if (gw->quit) {
		pthread_mutex_unlock(&gw->mu);
		pthread_mutex_unlock(&gw->presentMu);
		return GOOSIE_CLOSED;
	}
	// An unchanged frame is already on screen. Avoid copying the whole buffer and
	// recommitting an identical CGImage on every display tick. A dropped frame,
	// initial present, or resize still forces a fresh upload below.
	if (n <= 0 && !gw->need_full && gw->contentVersion > 0 &&
	    gw->lastW == w && gw->lastH == h && gw->lastStride == stride) {
		pthread_mutex_unlock(&gw->mu);
		pthread_mutex_unlock(&gw->presentMu);
		return GOOSIE_OK;
	}
	int fresh = 0;
	int slot = claimSurface(gw, w, h, stride, &fresh);
	if (slot < 0) {
		// Every surface is still being read by the display. Dropping this frame is the
		// only answer that does not block the UI thread - and the pixels it carried are
		// now missing from the screen, so the next present that gets a surface has to
		// upload everything rather than its own damage list.
		atomic_fetch_add(&gw->dropped, 1);
		gw->need_full = 1;
		pthread_mutex_unlock(&gw->mu);
		pthread_mutex_unlock(&gw->presentMu);
		return GOOSIE_DROPPED;
	}
	// A stale ring slot can be patched from the current composed backing store as long
	// as every committed change since its version was recorded. If a present was dropped
	// or that history is missing, force a full upload and invalidate the other baselines.
	int forceOtherFull = gw->need_full;
	int whole = fresh || gw->need_full || gw->surfVersion[slot] == 0;
	int applyDamage[4];
	const int *uploadDamage = damage;
	int uploadDamageCount = n;
	if (!whole && gw->surfVersion[slot] != gw->contentVersion) {
		if (!gw->pendingDamageValid[slot]) {
			whole = 1;
			forceOtherFull = 1;
		} else {
			int valid = 0;
			memcpy(applyDamage, gw->pendingDamage[slot], sizeof(applyDamage));
			valid = 1;
			for (int i = 0; i < n; i++) {
				int rect[4];
				if (clipDamageRect(damage + 4 * i, w, h, rect)) {
					includeDamageRect(applyDamage, &valid, rect);
				}
			}
			uploadDamage = applyDamage;
			uploadDamageCount = valid ? 1 : 0;
		}
	}
	if (whole) gw->need_full = 0; // this present carried every pixel the surface will show
	unsigned char *dst = gw->surf[slot];
	pthread_mutex_unlock(&gw->mu);

	if (whole) {
		upload(dst, pixels, w, h, stride, NULL, 0);
	} else {
		upload(dst, pixels, w, h, stride, uploadDamage, uploadDamageCount);
	}
	pthread_mutex_lock(&gw->mu);
	gw->surfVersion[slot] = ++gw->contentVersion;
	gw->pendingDamageValid[slot] = 0;
	gw->lastW = w;
	gw->lastH = h;
	gw->lastStride = stride;
	for (int i = 0; i < kGoosieSurfaceSlots; i++) {
		if (i == slot) continue;
		if (forceOtherFull) {
			gw->surfVersion[i] = 0;
			gw->pendingDamageValid[i] = 0;
			continue;
		}
		accumulateDamage(gw, i, damage, n, w, h, stride);
	}
	pthread_mutex_unlock(&gw->mu);
	atomic_fetch_add(&gw->queued, 1);
	commitSurface(gw, slot, w, h, stride);
	pthread_mutex_unlock(&gw->presentMu);
	return GOOSIE_OK;
}

void GoosieSetCursor(GoosieWindow *gw, int cursor) {
	if (!gw) return;
	// -[NSCursor set] is an AppKit call, so it goes to the main thread like every other
	// one here rather than being made wherever the frame path happened to be standing.
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gw->quit) return;
		[cursorFor(cursor) set];
	});
}

void GoosieSetIME(GoosieWindow *gw, int enabled) {
	if (!gw) return;
	// setIMEEnabled touches the view's input context, an AppKit object: main thread.
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gw->quit) return;
		[gw->view setIMEEnabled:enabled ? YES : NO];
	});
}

void GoosieSetAccessibility(GoosieWindow *gw, const GoosieAxNode *nodes, int n) {
	if (!gw) return;
	// The strings are copied on the calling thread, while the caller's memory is
	// guaranteed to still be there: when this returns, the caller frees its own
	// copies and nothing of the Go tree is retained.
	GoosieAxSnapshot *snap = NULL;
	if (nodes && n > 0) {
		snap = malloc(sizeof(*snap));
		if (snap) {
			snap->nodes = malloc(sizeof(GoosieAxNode) * (size_t)n);
			if (!snap->nodes) {
				free(snap);
				snap = NULL;
			} else {
				memcpy(snap->nodes, nodes, sizeof(GoosieAxNode) * (size_t)n);
				snap->n = n;
				for (int i = 0; i < n; i++) {
					snap->nodes[i].identifier = goosieAxCopy(snap->nodes[i].identifier);
					snap->nodes[i].label = goosieAxCopy(snap->nodes[i].label);
					snap->nodes[i].value = goosieAxCopy(snap->nodes[i].value);
					snap->nodes[i].href = goosieAxCopy(snap->nodes[i].href);
					snap->nodes[i].value_text = goosieAxCopy(snap->nodes[i].value_text);
				}
			}
		}
	}
	// Building elements touches AppKit objects, so the install happens on the main
	// thread like every other one here. The snapshot's ownership moves with the
	// block: setAccessibilityTree: frees it after copying the strings into elements,
	// and a window that quit before the block ran frees it here.
	pthread_mutex_lock(&gw->mu);
	GoosieAxSnapshot *stale = gw->axPending;
	gw->axPending = snap;
	int schedule = !gw->axScheduled;
	if (schedule) gw->axScheduled = 1;
	pthread_mutex_unlock(&gw->mu);
	if (stale) GoosieAxSnapshotFree(stale);
	if (!schedule) return;
	dispatch_async(dispatch_get_main_queue(), ^{
		for (;;) {
			pthread_mutex_lock(&gw->mu);
			GoosieAxSnapshot *nextSnap = gw->axPending;
			gw->axPending = NULL;
			if (!nextSnap || gw->quit) {
				gw->axScheduled = 0;
				pthread_mutex_unlock(&gw->mu);
				if (nextSnap) GoosieAxSnapshotFree(nextSnap);
				return;
			}
			pthread_mutex_unlock(&gw->mu);
			[gw->view setAccessibilityTree:nextSnap];
		}
	});
}

double GoosieScaleFactor(GoosieWindow *gw) {
	if (!gw) return 1.0;
	double s = atomic_load(&gw->scale);
	return s > 0 ? s : 1.0;
}

void GoosieSizeDevice(GoosieWindow *gw, int *w, int *h) {
	if (w) *w = gw ? atomic_load(&gw->devW) : 0;
	if (h) *h = gw ? atomic_load(&gw->devH) : 0;
}

void GoosieCounters(GoosieWindow *gw, int *queued, int *dropped, int *shed_vsyncs,
			    int *committed, int *vsyncs) {
	if (!gw) return;
	if (queued) *queued = atomic_load(&gw->queued);
	// The two kinds of loss are reported apart: a present dropped for want of a free
	// surface says the display is still holding every buffer, and a tick dropped for
	// want of a reader says the frame path did not come back. Added together, either
	// one can hide the other.
	if (dropped) *dropped = atomic_load(&gw->dropped);
	if (shed_vsyncs) *shed_vsyncs = atomic_load(&gw->shedVsyncs);
	if (committed) *committed = atomic_load(&gw->commits);
	if (vsyncs) *vsyncs = atomic_load(&gw->vsyncs);
}

void GoosieClose(GoosieWindow *gw) {
	if (!gw) return;
	stopDisplayLink(gw);
	pushQuit(gw);
	// Order the window out on the main thread (Close is called off-main). [win close]
	// fires windowWillClose: -> unregisterWindow:, which empties the registry and sets
	// appQuit when this was the last window, ending GoosieAppRun. setReleasedWhenClosed:NO
	// means close orders out without freeing, honoring the no-GoosieWindowFree contract.
	// gw is never freed, so the captured pointer stays valid; dispatch_async never blocks
	// the caller. unregisterWindow: is idempotent, so the close button's windowWillClose:
	// and this dispatched close cannot double-decrement.
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gw->window) [gw->window close];
	});
}

char *GoosieClipboardRead(void) {
	__block char *result = NULL;
	void (^block)(void) = ^{
		@autoreleasepool {
			NSPasteboard *pb = [NSPasteboard generalPasteboard];
			NSString *s = [pb stringForType:NSPasteboardTypeString];
			if (s) {
				const char *utf8 = [s UTF8String];
				if (utf8) result = strdup(utf8);
			}
		}
	};
	if ([NSThread isMainThread] || NSApp == nil || ![NSApp isRunning]) { block(); } else { dispatch_sync(dispatch_get_main_queue(), block); }
	return result;
}

char *GoosieClipboardReadHTML(void) {
	__block char *result = NULL;
	void (^block)(void) = ^{
		@autoreleasepool {
			NSPasteboard *pb = [NSPasteboard generalPasteboard];
			NSString *html = [pb stringForType:NSPasteboardTypeHTML];
			if (html) {
				const char *utf8 = [html UTF8String];
				if (utf8) result = strdup(utf8);
			}
		}
	};
	if ([NSThread isMainThread] || NSApp == nil || ![NSApp isRunning]) { block(); } else { dispatch_sync(dispatch_get_main_queue(), block); }
	return result;
}

void GoosieClipboardWrite(const char *text) {
	GoosieClipboardWriteRich(text, NULL);
}

void GoosieClipboardWriteRich(const char *text, const char *html) {
	void (^block)(void) = ^{
		@autoreleasepool {
			NSPasteboard *pb = [NSPasteboard generalPasteboard];
			[pb clearContents];
			NSMutableArray<NSPasteboardType> *types = [NSMutableArray array];
			if (text) [types addObject:NSPasteboardTypeString];
			if (html && html[0] != '\0') [types addObject:NSPasteboardTypeHTML];
			if (types.count > 0) [pb declareTypes:types owner:nil];
			if (text) {
				[pb setString:[NSString stringWithUTF8String:text]
				       forType:NSPasteboardTypeString];
			}
			if (html && html[0] != '\0') {
				[pb setString:[NSString stringWithUTF8String:html]
				       forType:NSPasteboardTypeHTML];
			}
		}
	};
	if ([NSThread isMainThread] || NSApp == nil || ![NSApp isRunning]) { block(); } else { dispatch_sync(dispatch_get_main_queue(), block); }
}

int GoosieChooseSavePath(GoosieWindow *gw, const char *directory,
	const char *filename, char **path) {
	if (path) *path = NULL;
	if (!gw || !directory || !filename || !path) return -1;
	__block int result = 0;
	void (^block)(void) = ^{
		@autoreleasepool {
			if (!gw->window || gw->quit) {
				result = -1;
				return;
			}
			NSSavePanel *panel = [NSSavePanel savePanel];
			[panel setCanCreateDirectories:YES];
			[panel setNameFieldStringValue:[NSString stringWithUTF8String:filename]];
			NSString *directoryPath = [NSString stringWithUTF8String:directory];
			if (directoryPath.length > 0) {
				[panel setDirectoryURL:[NSURL fileURLWithPath:directoryPath isDirectory:YES]];
			}
			if ([panel runModal] != NSModalResponseOK) return;
			NSURL *url = [panel URL];
			const char *selected = url ? [url fileSystemRepresentation] : NULL;
			if (!selected) {
				result = -1;
				return;
			}
			*path = strdup(selected);
			result = *path ? 1 : -1;
		}
	};
	if ([NSThread isMainThread]) {
		block();
	} else {
		dispatch_sync(dispatch_get_main_queue(), block);
	}
	return result;
}

int GoosieChooseFiles(GoosieWindow *gw, const char *extensions,
	const char *mimeTypes, int multiple, char **paths, int *count) {
	if (paths) *paths = NULL;
	if (count) *count = 0;
	if (!gw || !paths || !count) return -1;
	__block int result = 0;
	void (^block)(void) = ^{
		@autoreleasepool {
			if (!gw->window || gw->quit) {
				result = -1;
				return;
			}
			NSOpenPanel *panel = [NSOpenPanel openPanel];
			[panel setCanChooseFiles:YES];
			[panel setCanChooseDirectories:NO];
			[panel setAllowsMultipleSelection:(multiple != 0)];
			NSMutableArray<NSString *> *fileTypes = [NSMutableArray array];
			NSMutableArray *contentTypes = [NSMutableArray array];
			BOOL hasMIMETypes = NO;
			if (extensions && extensions[0] != '\0') {
				NSString *value = [NSString stringWithUTF8String:extensions];
				for (NSString *token in [value componentsSeparatedByString:@","]) {
					NSString *trimmed = [[token stringByTrimmingCharactersInSet:
						[NSCharacterSet whitespaceAndNewlineCharacterSet]] lowercaseString];
					if (trimmed.length == 0) continue;
					[fileTypes addObject:trimmed];
#if GOOSIE_HAS_UNIFORM_TYPE_IDENTIFIERS
					if (@available(macOS 11.0, *)) {
						UTType *type = [UTType typeWithFilenameExtension:trimmed];
						if (type) [contentTypes addObject:type];
					}
#endif
				}
			}
			if (mimeTypes && mimeTypes[0] != '\0') {
				hasMIMETypes = YES;
				NSString *value = [NSString stringWithUTF8String:mimeTypes];
				for (NSString *token in [value componentsSeparatedByString:@","]) {
					NSString *trimmed = [[token stringByTrimmingCharactersInSet:
						[NSCharacterSet whitespaceAndNewlineCharacterSet]] lowercaseString];
					if (trimmed.length == 0) continue;
#if GOOSIE_HAS_UNIFORM_TYPE_IDENTIFIERS
					if (@available(macOS 11.0, *)) {
						UTType *type = nil;
						// UTType has no wildcard MIME lookup, so map the groups a
						// page is most likely to name onto their public root type.
						if ([trimmed isEqualToString:@"image/*"]) {
							type = [UTType typeWithIdentifier:@"public.image"];
						} else if ([trimmed isEqualToString:@"audio/*"]) {
							type = [UTType typeWithIdentifier:@"public.audio"];
						} else if ([trimmed isEqualToString:@"video/*"]) {
							type = [UTType typeWithIdentifier:@"public.movie"];
						} else if ([trimmed isEqualToString:@"text/*"]) {
							type = [UTType typeWithIdentifier:@"public.text"];
						} else {
							type = [UTType typeWithMIMEType:trimmed];
						}
						if (type) [contentTypes addObject:type];
					}
#endif
				}
			}
#if GOOSIE_HAS_UNIFORM_TYPE_IDENTIFIERS
			if (@available(macOS 11.0, *)) {
				if (contentTypes.count > 0) [panel setAllowedContentTypes:contentTypes];
			} else
#endif
			{
				// The legacy extension list cannot express MIME types. Leave the
				// panel unfiltered instead of hiding files the page allowed.
				if (!hasMIMETypes && fileTypes.count > 0) {
					[panel setAllowedFileTypes:fileTypes];
				}
			}
			if ([panel runModal] != NSModalResponseOK) return;
			NSArray<NSURL *> *urls = [panel URLs];
			if (urls.count == 0) return;
			size_t bytes = 0;
			for (NSURL *url in urls) {
				const char *path = [url fileSystemRepresentation];
				if (path) bytes += strlen(path) + 1;
			}
			if (bytes == 0) {
				result = -1;
				return;
			}
			char *buffer = malloc(bytes);
			if (!buffer) {
				result = -1;
				return;
			}
			char *cursor = buffer;
			for (NSURL *url in urls) {
				const char *path = [url fileSystemRepresentation];
				if (!path) continue;
				size_t length = strlen(path);
				memcpy(cursor, path, length);
				cursor[length] = '\0';
				cursor += length + 1;
			}
			*paths = buffer;
			*count = (int)urls.count;
			result = 1;
		}
	};
	if ([NSThread isMainThread]) {
		block();
	} else {
		dispatch_sync(dispatch_get_main_queue(), block);
	}
	return result;
}

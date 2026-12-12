//go:build linux

#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <string.h>
#include "_cgo_export.h"

// Each Browser view is a WebKitWebView placed over the Wails webview with a GtkOverlay. Wails packs
// its webview into a box named "webview-box"; the first view moves that webview into an overlay
// in the same box. Views use one ephemeral WebKitWebContext, separate from the app's, so pages
// share no storage or scripts with Orchestra and their data is discarded when the app quits.

typedef struct {
  char *id;
  GtkWidget *view;
  GdkRectangle rect;
} Browser;

static GHashTable *browsers;
static GtkWidget *overlay, *appView;
static WebKitWebContext *context;

static gboolean web_scheme(const char *uri) {
  return uri && (g_ascii_strncasecmp(uri, "http://", 7) == 0 || g_ascii_strncasecmp(uri, "https://", 8) == 0);
}

static void emit(Browser *b, const char *kind, const char *uri, const char *message) {
  WebKitWebView *view = WEBKIT_WEB_VIEW(b->view);
  const char *current = webkit_web_view_get_uri(view);
  const char *title = webkit_web_view_get_title(view);
  orchestraBrowserEvent(b->id, (char *)kind, (char *)(uri ? uri : current ? current : ""), (char *)(title ? title : ""),
                        (char *)(message ? message : ""), webkit_web_view_is_loading(view),
                        webkit_web_view_can_go_back(view), webkit_web_view_can_go_forward(view),
                        webkit_web_view_get_estimated_load_progress(view));
}

static void state_changed(GObject *object, GParamSpec *spec, gpointer data) { emit(data, "state", NULL, NULL); }
static void history_changed(WebKitBackForwardList *list, WebKitBackForwardListItem *added, gpointer removed,
                            gpointer data) {
  emit(data, "state", NULL, NULL);
}

static gboolean load_failed(WebKitWebView *view, WebKitLoadEvent event, char *uri, GError *error, gpointer data) {
  // Stopping, a new navigation and cancelled downloads interrupt loads without failing them.
  if (g_error_matches(error, WEBKIT_NETWORK_ERROR, WEBKIT_NETWORK_ERROR_CANCELLED) ||
      g_error_matches(error, WEBKIT_POLICY_ERROR, WEBKIT_POLICY_ERROR_FRAME_LOAD_INTERRUPTED_BY_POLICY_CHANGE) ||
      g_error_matches(error, WEBKIT_PLUGIN_ERROR, WEBKIT_PLUGIN_ERROR_WILL_HANDLE_LOAD))
    return TRUE;
  emit(data, "error", uri, error->message);
  // The frontend shows the error with retry and external opening actions instead of WebKit's page.
  return TRUE;
}

static void process_terminated(WebKitWebView *view, WebKitWebProcessTerminationReason reason, gpointer data) {
  emit(data, "error", NULL, "The page stopped unexpectedly.");
}

static gboolean decide_policy(WebKitWebView *view, WebKitPolicyDecision *decision, WebKitPolicyDecisionType type,
                              gpointer data) {
  Browser *b = data;
  if (type == WEBKIT_POLICY_DECISION_TYPE_RESPONSE) {
    WebKitResponsePolicyDecision *response = WEBKIT_RESPONSE_POLICY_DECISION(decision);
    if (webkit_response_policy_decision_is_mime_type_supported(response)) return FALSE;
    WebKitURIRequest *request = webkit_response_policy_decision_get_request(response);
    emit(b, "download", webkit_uri_request_get_uri(request), NULL);
    webkit_policy_decision_ignore(decision);
    return TRUE;
  }
  WebKitNavigationAction *action =
      webkit_navigation_policy_decision_get_navigation_action(WEBKIT_NAVIGATION_POLICY_DECISION(decision));
  const char *uri = webkit_uri_request_get_uri(webkit_navigation_action_get_request(action));
  if (type == WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION) {
    // Pages never get a second window; HTTP(S) popups become new Browser views without an opener.
    if (web_scheme(uri))
      emit(b, "popup", uri, NULL);
    else if (uri && *uri && strcmp(uri, "about:blank") != 0)
      emit(b, "unsupported", uri, NULL);
    webkit_policy_decision_ignore(decision);
    return TRUE;
  }
  if (web_scheme(uri)) {
    // Control-click opens the link in a new Browser view, as in other browsers.
    if (webkit_navigation_action_get_navigation_type(action) == WEBKIT_NAVIGATION_TYPE_LINK_CLICKED &&
        (webkit_navigation_action_get_modifiers(action) & GDK_CONTROL_MASK)) {
      emit(b, "popup", uri, NULL);
      webkit_policy_decision_ignore(decision);
      return TRUE;
    }
    return FALSE;
  }
  if (uri && (strcmp(uri, "about:blank") == 0 || g_ascii_strncasecmp(uri, "data:", 5) == 0 ||
              g_ascii_strncasecmp(uri, "blob:", 5) == 0))
    return FALSE;
  emit(b, "unsupported", uri, NULL);
  webkit_policy_decision_ignore(decision);
  return TRUE;
}

static GtkWidget *create_view(WebKitWebView *view, WebKitNavigationAction *action, gpointer data) { return NULL; }

static GtkWidget *find_named(GtkWidget *widget, const char *name) {
  if (g_strcmp0(gtk_widget_get_name(widget), name) == 0) return widget;
  if (!GTK_IS_CONTAINER(widget)) return NULL;
  GList *children = gtk_container_get_children(GTK_CONTAINER(widget));
  GtkWidget *found = NULL;
  for (GList *l = children; l && !found; l = l->next) found = find_named(l->data, name);
  g_list_free(children);
  return found;
}

static gboolean child_position(GtkOverlay *o, GtkWidget *widget, GdkRectangle *allocation, gpointer data) {
  Browser *b = g_object_get_data(G_OBJECT(widget), "orchestra-browser");
  if (!b) return FALSE;
  *allocation = b->rect;
  return TRUE;
}

// Moves the Wails webview into an overlay inside its box, once.
static gboolean setup(void) {
  if (overlay) return TRUE;
  GList *windows = gtk_window_list_toplevels();
  GtkWidget *box = NULL;
  for (GList *l = windows; l && !box; l = l->next) box = find_named(l->data, "webview-box");
  g_list_free(windows);
  if (!box) return FALSE;
  GList *children = gtk_container_get_children(GTK_CONTAINER(box));
  appView = children ? children->data : NULL;
  g_list_free(children);
  if (!appView || !WEBKIT_IS_WEB_VIEW(appView)) return FALSE;
  gboolean focused = gtk_widget_has_focus(appView);
  g_object_ref(appView);
  gtk_container_remove(GTK_CONTAINER(box), appView);
  overlay = gtk_overlay_new();
  gtk_container_add(GTK_CONTAINER(overlay), appView);
  g_object_unref(appView);
  g_signal_connect(overlay, "get-child-position", G_CALLBACK(child_position), NULL);
  gtk_box_pack_start(GTK_BOX(box), overlay, TRUE, TRUE, 0);
  gtk_widget_show_all(overlay);
  if (focused) gtk_widget_grab_focus(appView);
  browsers = g_hash_table_new(g_str_hash, g_str_equal);
  context = webkit_web_context_new_ephemeral();
  return TRUE;
}

static void release_focus(Browser *b) {
  if (appView && gtk_widget_has_focus(b->view)) gtk_widget_grab_focus(appView);
}

static void load(Browser *b, const char *uri) {
  if (web_scheme(uri)) webkit_web_view_load_uri(WEBKIT_WEB_VIEW(b->view), uri);
}

static Browser *create(const char *id) {
  Browser *b = g_new0(Browser, 1);
  b->id = g_strdup(id);
  b->view = GTK_WIDGET(g_object_new(WEBKIT_TYPE_WEB_VIEW, "web-context", context, NULL));
  g_object_ref_sink(b->view);
  g_object_set_data(G_OBJECT(b->view), "orchestra-browser", b);
  WebKitSettings *settings = webkit_web_view_get_settings(WEBKIT_WEB_VIEW(b->view));
  webkit_settings_set_enable_developer_extras(settings, TRUE);
  webkit_settings_set_javascript_can_open_windows_automatically(settings, FALSE);
  for (const char **p = (const char *[]){"notify::title", "notify::uri", "notify::is-loading",
                                         "notify::estimated-load-progress", NULL};
       *p; p++)
    g_signal_connect(b->view, *p, G_CALLBACK(state_changed), b);
  g_signal_connect(webkit_web_view_get_back_forward_list(WEBKIT_WEB_VIEW(b->view)), "changed",
                   G_CALLBACK(history_changed), b);
  g_signal_connect(b->view, "load-failed", G_CALLBACK(load_failed), b);
  g_signal_connect(b->view, "web-process-terminated", G_CALLBACK(process_terminated), b);
  g_signal_connect(b->view, "decide-policy", G_CALLBACK(decide_policy), b);
  g_signal_connect(b->view, "create", G_CALLBACK(create_view), b);
  gtk_overlay_add_overlay(GTK_OVERLAY(overlay), b->view);
  g_hash_table_insert(browsers, b->id, b);
  return b;
}

static void destroy(Browser *b) {
  release_focus(b);
  g_signal_handlers_disconnect_by_data(webkit_web_view_get_back_forward_list(WEBKIT_WEB_VIEW(b->view)), b);
  g_signal_handlers_disconnect_by_data(b->view, b);
  webkit_web_view_stop_loading(WEBKIT_WEB_VIEW(b->view));
  g_hash_table_remove(browsers, b->id);
  gtk_container_remove(GTK_CONTAINER(overlay), b->view);
  g_object_set_data(G_OBJECT(b->view), "orchestra-browser", NULL);
  g_object_unref(b->view);
  g_free(b->id);
  g_free(b);
}

// Calls from Go run on other threads, so each is queued for the GTK main loop.
typedef struct {
  int op;
  char *id, *command, *uri;
  GdkRectangle rect;
} Op;

enum { OP_SHOW, OP_HIDE, OP_CLOSE, OP_COMMAND };

static gboolean run(gpointer data) {
  Op *op = data;
  if (setup()) {
    Browser *b = g_hash_table_lookup(browsers, op->id);
    if (op->op == OP_SHOW) {
      gboolean created = !b;
      if (!b) b = create(op->id);
      b->rect = op->rect;
      gtk_widget_show(b->view);
      gtk_widget_queue_resize(overlay);
      if (created) {
        load(b, op->uri);
        emit(b, "state", NULL, NULL);
      }
    } else if (b && op->op == OP_HIDE) {
      release_focus(b);
      gtk_widget_hide(b->view);
    } else if (b && op->op == OP_CLOSE) {
      destroy(b);
    } else if (b && op->op == OP_COMMAND) {
      WebKitWebView *view = WEBKIT_WEB_VIEW(b->view);
      if (strcmp(op->command, "navigate") == 0)
        load(b, op->uri);
      else if (strcmp(op->command, "back") == 0)
        webkit_web_view_go_back(view);
      else if (strcmp(op->command, "forward") == 0)
        webkit_web_view_go_forward(view);
      else if (strcmp(op->command, "reload") == 0 && webkit_web_view_get_uri(view))
        webkit_web_view_reload(view);
      else if (strcmp(op->command, "stop") == 0)
        webkit_web_view_stop_loading(view);
      else if (strcmp(op->command, "toggleDevTools") == 0) {
        WebKitWebInspector *inspector = webkit_web_view_get_inspector(view);
        if (webkit_web_inspector_get_web_view(inspector))
          webkit_web_inspector_close(inspector);
        else
          webkit_web_inspector_show(inspector);
      } else if (strcmp(op->command, "focus") == 0 && gtk_widget_get_visible(b->view))
        gtk_widget_grab_focus(b->view);
    }
  }
  g_free(op->id);
  g_free(op->command);
  g_free(op->uri);
  g_free(op);
  return G_SOURCE_REMOVE;
}

static void queue(int kind, const char *id, const char *command, const char *uri, double x, double y, double w,
                  double h) {
  Op *op = g_new0(Op, 1);
  op->op = kind;
  op->id = g_strdup(id);
  op->command = g_strdup(command ? command : "");
  op->uri = g_strdup(uri ? uri : "");
  op->rect = (GdkRectangle){(int)x, (int)y, MAX((int)w, 1), MAX((int)h, 1)};
  gdk_threads_add_idle(run, op);
}

void orchestraBrowserShow(char *id, char *uri, double x, double y, double w, double h) {
  queue(OP_SHOW, id, NULL, uri, x, y, w, h);
}
void orchestraBrowserHide(char *id) { queue(OP_HIDE, id, NULL, NULL, 0, 0, 0, 0); }
void orchestraBrowserClose(char *id) { queue(OP_CLOSE, id, NULL, NULL, 0, 0, 0, 0); }
void orchestraBrowserCommand(char *id, char *command, char *uri) { queue(OP_COMMAND, id, command, uri, 0, 0, 0, 0); }

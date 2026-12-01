package appearance

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

static gboolean orchestraApplyIcon(gpointer data) {
    GdkPixbuf *icon = data;
    gtk_window_set_default_icon(icon);
    GList *windows = gtk_window_list_toplevels();
    for (GList *w = windows; w; w = w->next) {
        gtk_window_set_icon(GTK_WINDOW(w->data), icon);
    }
    g_list_free(windows);
    g_object_unref(icon);
    return G_SOURCE_REMOVE;
}
static void orchestraSetIcon(const void *data, size_t length) {
    GdkPixbufLoader *loader = gdk_pixbuf_loader_new();
    if (gdk_pixbuf_loader_write(loader, data, length, NULL) &&
        gdk_pixbuf_loader_close(loader, NULL)) {
        GdkPixbuf *icon = gdk_pixbuf_loader_get_pixbuf(loader);
        if (icon) g_idle_add(orchestraApplyIcon, g_object_ref(icon));
    }
    g_object_unref(loader);
}
*/
import "C"
import "unsafe"

// SetAppIcon applies the selected icon on GTK's main loop.
func SetAppIcon(png []byte) {
	if len(png) > 0 {
		C.orchestraSetIcon(unsafe.Pointer(&png[0]), C.size_t(len(png)))
	}
}

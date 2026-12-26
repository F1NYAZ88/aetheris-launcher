#ifdef __linux__

#include "ui_linux_gtk.h"
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>
#include <dlfcn.h>
#include <string.h>

extern void goOnLinuxDialogResult(int req_id, const char *path);
extern void goCancelLinuxDialogs(void);
extern void goOnLinuxWindowActive(int active);

static GtkWidget *g_main_win = NULL;
static WebKitWebView *g_main_web = NULL;
static gint g_ui_running = FALSE;

static void apply_webkit_bg(WebKitWebView *wv, gboolean is_dark) {
	if (!wv) return;
	GdkRGBA bg;
	if (is_dark) {
		bg = (GdkRGBA){0.067, 0.071, 0.078, 1.0}; // #111214
	} else {
		bg = (GdkRGBA){0.961, 0.961, 0.969, 1.0}; // #f5f5f7
	}
	webkit_web_view_set_background_color(wv, &bg);
}

static void apply_gtk_theme_setting(gboolean is_dark) {
	GtkSettings *settings = gtk_settings_get_default();
	if (settings) {
		g_object_set(settings, "gtk-application-prefer-dark-theme", is_dark, NULL);
	}
	apply_webkit_bg(g_main_web, is_dark);
}

static gboolean on_context_menu(WebKitWebView *wv, WebKitContextMenu *menu, GdkEvent *event, WebKitHitTestResult *hit, gpointer user_data) {
	(void)wv; (void)menu; (void)event; (void)hit; (void)user_data;
	return TRUE;
}

static gboolean on_focus_in(GtkWidget *w, GdkEventFocus *e, gpointer data) {
	(void)w; (void)e; (void)data;
	goOnLinuxWindowActive(1);
	return FALSE;
}

static gboolean on_focus_out(GtkWidget *w, GdkEventFocus *e, gpointer data) {
	(void)w; (void)e; (void)data;
	goOnLinuxWindowActive(0);
	return FALSE;
}

static void on_main_destroy(GtkWidget *w, gpointer data) {
	(void)w; (void)data;
	g_atomic_int_set(&g_ui_running, FALSE);
	g_main_win = NULL;
	g_main_web = NULL;
	gtk_main_quit();
}

extern int goLinuxTrayMode(void);
extern void goLinuxPlay(void);

G_GNUC_BEGIN_IGNORE_DEPRECATIONS
static GtkStatusIcon *tray_icon;
static GObject *indicator;
static GtkWidget *tray_menu;
static gboolean has_watcher;

static void watcher_changed(GDBusConnection *bus, const gchar *name, const gchar *owner, gpointer arg) {
	(void)bus; (void)name; (void)owner; (void)arg;
	has_watcher = TRUE;
}

static void watcher_lost(GDBusConnection *bus, const gchar *name, gpointer arg) {
	(void)bus; (void)name; (void)arg;
	if (has_watcher && g_main_win && !gtk_widget_get_visible(g_main_win))
		aetheris_linux_set_visible(1);
	has_watcher = FALSE;
}

static void tray_open(void) {
	aetheris_linux_set_visible(1);
}

static void tray_play(void) {
	tray_open();
	goLinuxPlay();
}

static void tray_popup(GtkStatusIcon *icon, guint button, guint when, gpointer arg) {
	(void)arg;
	gtk_menu_popup(GTK_MENU(tray_menu), NULL, NULL, gtk_status_icon_position_menu, icon, button, when);
}

static void tray_item(const char *text, GCallback callback) {
	GtkWidget *item = gtk_menu_item_new_with_label(text);
	g_signal_connect_swapped(item, "activate", callback, NULL);
	gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu), item);
}

// Load Ayatana at runtime on Wayland/KDE. Plain GTK3 remains sufficient.
static guint setup_tray(const char *icon_path) {
	tray_menu = gtk_menu_new();
	tray_item("Открыть Aetheris", G_CALLBACK(tray_open));
	tray_item("Играть", G_CALLBACK(tray_play));
	tray_item("Выход", G_CALLBACK(aetheris_linux_quit));
	gtk_widget_show_all(tray_menu);
	void *lib = dlopen("libayatana-appindicator3.so.1", RTLD_LAZY | RTLD_LOCAL);
	if (lib && icon_path && *icon_path) {
		GObject *(*create)(const char*, const char*, int) = dlsym(lib, "app_indicator_new");
		void (*set_status)(GObject*, int) = dlsym(lib, "app_indicator_set_status");
		void (*set_menu)(GObject*, GtkMenu*) = dlsym(lib, "app_indicator_set_menu");
		void (*set_icon_full)(GObject*, const char*, const char*) = dlsym(lib, "app_indicator_set_icon_full");
		if (create && set_status && set_menu)
			indicator = create("aetheris-launcher", icon_path, 0);
		if (indicator) {
			if (set_icon_full)
				set_icon_full(indicator, icon_path, "Aetheris");
			set_menu(indicator, GTK_MENU(tray_menu));
			set_status(indicator, 1);
			return g_bus_watch_name(G_BUS_TYPE_SESSION, "org.kde.StatusNotifierWatcher",
				G_BUS_NAME_WATCHER_FLAGS_NONE, watcher_changed, watcher_lost, NULL, NULL);
		}
	}
	tray_icon = gtk_status_icon_new_from_pixbuf(gtk_window_get_icon(GTK_WINDOW(g_main_win)));
	gtk_status_icon_set_tooltip_text(tray_icon, "Aetheris");
	g_signal_connect_swapped(tray_icon, "activate", G_CALLBACK(tray_open), NULL);
	g_signal_connect(tray_icon, "popup-menu", G_CALLBACK(tray_popup), NULL);
	gtk_status_icon_set_visible(tray_icon, TRUE);
	return 0;
}

static void hide_to_tray(void) {
	goOnLinuxWindowActive(0);
	if (has_watcher || (tray_icon && gtk_status_icon_is_embedded(tray_icon)))
		gtk_widget_hide(g_main_win);
	else
		gtk_window_iconify(GTK_WINDOW(g_main_win));
}

static gboolean on_delete(GtkWidget *win, GdkEvent *event, gpointer data) {
	(void)win; (void)event; (void)data;
	if (!goLinuxTrayMode()) return FALSE;
	hide_to_tray();
	return TRUE;
}
G_GNUC_END_IGNORE_DEPRECATIONS

void aetheris_linux_run(const char *icon_path, const char *url, const unsigned char *icon_png, int icon_len, int is_dark) {
	int argc = 0;
	char **argv = NULL;
	gtk_init(&argc, &argv);

	g_main_win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_title(GTK_WINDOW(g_main_win), "Aetheris");
	gtk_window_set_default_size(GTK_WINDOW(g_main_win), 1080, 700);
	gtk_window_set_position(GTK_WINDOW(g_main_win), GTK_WIN_POS_CENTER);

	GdkGeometry min_geom;
	memset(&min_geom, 0, sizeof(min_geom));
	min_geom.min_width = 880;
	min_geom.min_height = 580;
	gtk_window_set_geometry_hints(GTK_WINDOW(g_main_win), NULL, &min_geom, GDK_HINT_MIN_SIZE);

	if (icon_png != NULL && icon_len > 0) {
		GdkPixbufLoader *loader = gdk_pixbuf_loader_new();
		if (loader) {
			if (gdk_pixbuf_loader_write(loader, icon_png, (gsize)icon_len, NULL)) {
				gdk_pixbuf_loader_close(loader, NULL);
				GdkPixbuf *pix = gdk_pixbuf_loader_get_pixbuf(loader);
				if (pix) {
					gtk_window_set_icon(GTK_WINDOW(g_main_win), pix);
				}
			}
			g_object_unref(loader);
		}
	}

	guint watch = setup_tray(icon_path);
	g_signal_connect(g_main_win, "delete-event", G_CALLBACK(on_delete), NULL);
	g_main_web = WEBKIT_WEB_VIEW(webkit_web_view_new());
	WebKitSettings *wk_settings = webkit_web_view_get_settings(g_main_web);
	webkit_settings_set_enable_developer_extras(wk_settings, FALSE);

	apply_gtk_theme_setting(is_dark != 0);

	g_signal_connect(g_main_web, "context-menu", G_CALLBACK(on_context_menu), NULL);
	g_signal_connect(g_main_win, "focus-in-event", G_CALLBACK(on_focus_in), NULL);
	g_signal_connect(g_main_win, "focus-out-event", G_CALLBACK(on_focus_out), NULL);
	g_signal_connect(g_main_win, "destroy", G_CALLBACK(on_main_destroy), NULL);

	gtk_container_add(GTK_CONTAINER(g_main_win), GTK_WIDGET(g_main_web));
	webkit_web_view_load_uri(g_main_web, url);
	gtk_widget_show_all(g_main_win);

	g_atomic_int_set(&g_ui_running, TRUE);
	gtk_main();
	goCancelLinuxDialogs();
	if (watch) g_bus_unwatch_name(watch);
	g_clear_object(&indicator);
	g_clear_object(&tray_icon);
}

static gboolean idle_set_visible(gpointer data) {
	int visible = GPOINTER_TO_INT(data);
	if (!g_main_win) return G_SOURCE_REMOVE;
	if (visible == 2) {
		goOnLinuxWindowActive(0);
		gtk_window_iconify(GTK_WINDOW(g_main_win));
	} else if (visible) {
		gtk_window_deiconify(GTK_WINDOW(g_main_win));
		gtk_widget_show_all(g_main_win);
		gtk_window_present(GTK_WINDOW(g_main_win));
		goOnLinuxWindowActive(1);
	} else {
		hide_to_tray();
	}
	return G_SOURCE_REMOVE;
}

void aetheris_linux_set_visible(int visible) {
	if (!g_atomic_int_get(&g_ui_running)) return;
	g_idle_add(idle_set_visible, GINT_TO_POINTER(visible));
}

static gboolean idle_set_theme(gpointer data) {
	int dark = GPOINTER_TO_INT(data);
	apply_gtk_theme_setting(dark != 0);
	return G_SOURCE_REMOVE;
}

void aetheris_linux_set_theme(int dark) {
	if (!g_atomic_int_get(&g_ui_running)) return;
	g_idle_add(idle_set_theme, GINT_TO_POINTER(dark));
}

static gboolean idle_quit(gpointer data) {
	(void)data;
	if (g_main_win) {
		gtk_widget_destroy(g_main_win);
	} else if (g_atomic_int_get(&g_ui_running)) {
		gtk_main_quit();
	}
	return G_SOURCE_REMOVE;
}

void aetheris_linux_quit(void) {
	if (g_atomic_int_get(&g_ui_running)) {
		g_idle_add(idle_quit, NULL);
	}
}

typedef struct {
	int req_id;
	int mode;
	char *title;
} dialog_req_t;

static gboolean idle_pick_dialog(gpointer data) {
	dialog_req_t *req = (dialog_req_t *)data;
	GtkFileChooserAction action = req->mode == 0 ? GTK_FILE_CHOOSER_ACTION_SELECT_FOLDER : GTK_FILE_CHOOSER_ACTION_OPEN;
	GtkWindow *parent = g_main_win ? GTK_WINDOW(g_main_win) : NULL;
	GtkWidget *dialog = gtk_file_chooser_dialog_new(
		req->title ? req->title : "Выбор",
		parent,
		action,
		"Отмена", GTK_RESPONSE_CANCEL,
		"Выбрать", GTK_RESPONSE_ACCEPT,
		NULL
	);

	char *selected = NULL;
	if (gtk_dialog_run(GTK_DIALOG(dialog)) == GTK_RESPONSE_ACCEPT) {
		selected = gtk_file_chooser_get_filename(GTK_FILE_CHOOSER(dialog));
	}
	gtk_widget_destroy(dialog);

	goOnLinuxDialogResult(req->req_id, selected ? selected : "");
	if (selected) g_free(selected);
	if (req->title) free(req->title);
	free(req);
	return G_SOURCE_REMOVE;
}

void aetheris_linux_pick_dialog(int req_id, int mode, const char *title) {
	if (!g_atomic_int_get(&g_ui_running)) {
		goOnLinuxDialogResult(req_id, "");
		return;
	}
	dialog_req_t *req = (dialog_req_t *)malloc(sizeof(dialog_req_t));
	req->req_id = req_id;
	req->mode = mode;
	req->title = title ? strdup(title) : NULL;
	g_idle_add(idle_pick_dialog, req);
}

#endif

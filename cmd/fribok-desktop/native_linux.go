//go:build desktop && linux

package main

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>

// The webview library puts the WebKitWebView directly inside the GtkWindow.
static WebKitWebView *view_of(void *win) {
	return WEBKIT_WEB_VIEW(gtk_bin_get_child(GTK_BIN(win)));
}

static void message(GtkWindow *win, GtkMessageType type, const char *text) {
	GtkWidget *dlg = gtk_message_dialog_new(win, GTK_DIALOG_MODAL, type,
		GTK_BUTTONS_CLOSE, "%s", text);
	gtk_dialog_run(GTK_DIALOG(dlg));
	gtk_widget_destroy(dlg);
}

// A download needs a destination before WebKit starts writing: ask with a
// native save dialog, suggesting the file name from Content-Disposition.
static gboolean on_decide_destination(WebKitDownload *dl, const gchar *suggested, gpointer win) {
	GtkWidget *dlg = gtk_file_chooser_dialog_new("Spara som", GTK_WINDOW(win),
		GTK_FILE_CHOOSER_ACTION_SAVE, "Avbryt", GTK_RESPONSE_CANCEL,
		"Spara", GTK_RESPONSE_ACCEPT, NULL);
	GtkFileChooser *fc = GTK_FILE_CHOOSER(dlg);
	gtk_file_chooser_set_do_overwrite_confirmation(fc, TRUE);
	const gchar *dir = g_get_user_special_dir(G_USER_DIRECTORY_DOWNLOAD);
	if (dir != NULL) gtk_file_chooser_set_current_folder(fc, dir);
	gtk_file_chooser_set_current_name(fc, suggested != NULL ? suggested : "fribok");
	if (gtk_dialog_run(GTK_DIALOG(dlg)) == GTK_RESPONSE_ACCEPT) {
		gchar *uri = gtk_file_chooser_get_uri(fc);
		webkit_download_set_allow_overwrite(dl, TRUE); // confirmed in the dialog
		webkit_download_set_destination(dl, uri);
		g_free(uri);
	} else {
		webkit_download_cancel(dl);
	}
	gtk_widget_destroy(dlg);
	return TRUE;
}

static void on_failed(WebKitDownload *dl, GError *err, gpointer win) {
	// Cancelling the save dialog also ends up here; stay quiet about that.
	if (g_error_matches(err, WEBKIT_DOWNLOAD_ERROR, WEBKIT_DOWNLOAD_ERROR_CANCELLED_BY_USER)) return;
	message(GTK_WINDOW(win), GTK_MESSAGE_ERROR, err->message);
}

static void on_download_started(WebKitWebContext *ctx, WebKitDownload *dl, gpointer win) {
	g_signal_connect(dl, "decide-destination", G_CALLBACK(on_decide_destination), win);
	g_signal_connect(dl, "failed", G_CALLBACK(on_failed), win);
}

static void install_downloads(void *win) {
	WebKitWebContext *ctx = webkit_web_view_get_context(view_of(win));
	g_signal_connect(ctx, "download-started", G_CALLBACK(on_download_started), win);
}

static void print_page(void *win) {
	WebKitPrintOperation *op = webkit_print_operation_new(view_of(win));
	webkit_print_operation_run_dialog(op, GTK_WINDOW(win));
	g_object_unref(op);
}
*/
import "C"

import (
	"unsafe"

	webview "github.com/webview/webview_go"
)

// printScript routes Ctrl+P and window.print() to the native print dialog,
// which WebKitGTK does not open on its own in an embedded view.
const printScript = `
window.print = function () { window.fribokPrint(); };
window.addEventListener('keydown', function (e) {
  if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'p') {
    e.preventDefault();
    window.fribokPrint();
  }
}, true);
`

// installNative adds what the bare webview lacks: a save dialog for
// downloads (SIE export, PDFs, backup) and a print dialog.
func installNative(w webview.WebView) {
	win := w.Window()
	C.install_downloads(win)
	w.Bind("fribokPrint", func() {
		w.Dispatch(func() { C.print_page(unsafe.Pointer(win)) })
	})
	w.Init(printScript)
}

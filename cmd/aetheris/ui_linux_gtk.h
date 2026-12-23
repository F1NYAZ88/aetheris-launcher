#ifndef AETHERIS_UI_LINUX_GTK_H
#define AETHERIS_UI_LINUX_GTK_H

void aetheris_linux_run(const char *icon_path, const char *url, const unsigned char *icon_png, int icon_len, int is_dark);
void aetheris_linux_set_visible(int visible);
void aetheris_linux_set_theme(int dark);
void aetheris_linux_pick_dialog(int req_id, int mode, const char *title);
void aetheris_linux_quit(void);

#endif

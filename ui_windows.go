package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	w "github.com/pion/webrtc/v4"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

func row(c ...Widget) Composite {
	return Composite{Layout: HBox{MarginsZero: true, Spacing: 9}, Children: c}
}
func button(t string, f func()) PushButton {
	return PushButton{Text: t, OnClicked: f, MinSize: Size{Height: 32}}
}
func title(t string) Label {
	return Label{Text: t, Font: Font{Family: "Segoe UI", PointSize: 14, Bold: true}, TextColor: walk.RGB(17, 77, 112)}
}
func keys(m map[string]bool) []string {
	a := []string{}
	for k := range m {
		a = append(a, k)
	}
	sort.Strings(a)
	return a
}
func number(e *walk.LineEdit) int { n, _ := strconv.Atoi(strings.TrimSpace(e.Text())); return n }
func main() {
	runtime.LockOSThread()
	var win *walk.MainWindow
	var tabs *walk.TabWidget
	var state, info, network, step *walk.Label
	var input, output, history *walk.TextEdit
	var port, local, turn, user, pass *walk.LineEdit
	var lan *walk.CheckBox
	var proto *walk.ComboBox
	var remote, mine, bindings *walk.ListBox
	var yours, links []string
	var target *walk.Label
	var copyAddr *walk.PushButton
	selected := func() string {
		if bindings != nil {
			i := bindings.CurrentIndex()
			if i >= 0 && i < len(links) {
				return strings.Fields(links[i])[0]
			}
		}
		return ""
	}
	showTarget := func() {
		if target == nil || copyAddr == nil {
			return
		}
		t := selected()
		copyAddr.SetEnabled(t != "")
		if t == "" {
			t = "Нет активных подключений"
		}
		target.SetText(t)
	}
	var rev *walk.PushButton
	var upd *walk.PushButton
	var updateStatus *walk.Label
	var available release
	var checking bool
	var host, accept, copyBtn, reset, share, listen, adapter *walk.PushButton
	var busy, connected bool
	var prev, oldState, oldMsg string
	var services []string
	log := func(t string) {
		if r := []rune(t); len(r) > 78 {
			info.SetText(string(r[:74]) + "…")
		} else {
			info.SetText(t)
		}
		history.AppendText(time.Now().Format("15:04:05") + "    " + t + "\r\n")
	}
	alert := func(t string) { walk.MsgBox(win, "CraftLink", t, walk.MsgBoxIconWarning) }
	copyText := func(t string) {
		if t == "" {
			return
		}
		if e := walk.Clipboard().SetText(t); e != nil {
			alert(e.Error())
		} else {
			log("Скопировано в буфер обмена")
		}
	}
	var friendControls func()
	var partner string
	refresh := func() {
		if busy {
			return
		}
		friendControls()
		status := "Нет соединения"
		ip := "Адаптер выключен"
		online := false
		list := []string{}
		var own, activeLinks []string
		active := 0
		if s != nil {
			s.Lock()
			online = !s.dead && s.dc.ReadyState() == w.DataChannelStateOpen
			status = "Устанавливаем соединение"
			if role == "host" {
				status = "Ждём ответ друга"
			}
			if role == "join" {
				status = "Отправьте ответ другу"
			}
			if online {
				status = "На связи"
			} else if s.dead {
				status = "Связь прервана. Отключитесь и повторите обмен"
			}
			list = keys(s.remote)
			own = keys(s.allowed)
			for l, r := range s.links {
				activeLinks = append(activeLinks, linkText(l, r))
			}
			sort.Strings(activeLinks)
			active = len(s.streams)
			if s.ip != "" {
				ip = "Мой IP   " + s.ip + "     •     Друг ещё не включил адаптер"
				if s.other {
					other := "10.231.97.1"
					if s.ip == other {
						other = "10.231.97.2"
					}
					ip = "Мой IP   " + s.ip + "       IP друга   " + other
				}
			}
			if s.other && s.ip == "" {
				ip = "Друг включил адаптер. Включите свой для связи по IP."
			}
			adapter.SetEnabled(online && s.ip == "")
			if s.msg != "" && s.msg != oldMsg {
				log(s.msg)
				oldMsg = s.msg
			}
			s.Unlock()
		} else {
			adapter.SetEnabled(false)
		}
		if status != oldState {
			log(status)
			oldState = status
		}
		if online && !connected {
			tabs.SetCurrentIndex(1)
		}
		connected = online
		state.SetText(fmt.Sprintf("%s    ·    Потоков %d", status, active))
		network.SetText(ip)
		host.SetEnabled(s == nil)
		reset.SetEnabled(s != nil)
		accept.SetEnabled(s == nil || role == "host")
		input.SetEnabled(s == nil || role == "host")
		copyBtn.SetEnabled(code != "")
		share.SetEnabled(online)
		listen.SetEnabled(online && len(list) > 0)
		if role == "host" {
			step.SetText("Отправьте свой код другу. Вставьте его ответ в верхнее поле.")
			accept.SetText("Соединиться")
		} else if role == "join" {
			step.SetText("Скопируйте нижний код и отправьте его создателю приглашения.")
			accept.SetText("Создать ответ")
		} else {
			step.SetText("Создайте приглашение или вставьте полученный код в верхнее поле.")
			accept.SetText("Создать ответ")
		}
		if output.Text() != code {
			output.SetText(code)
		}
		if strings.Join(yours, ",") != strings.Join(own, ",") {
			yours = own
			mine.SetModel(serviceRows(own))
			if len(own) > 0 {
				mine.SetCurrentIndex(0)
			}
		}
		rev.SetEnabled(online && len(own) > 0)
		if strings.Join(list, ",") != prev {
			services = list
			prev = strings.Join(list, ",")
			remote.SetModel(serviceRows(list))
			if len(list) > 0 {
				remote.SetCurrentIndex(0)
			}
		}
		if strings.Join(links, ",") != strings.Join(activeLinks, ",") {
			links = activeLinks
			bindings.SetModel(links)
			showTarget()
			if len(links) > 0 {
				bindings.SetCurrentIndex(len(links) - 1)
			}
		}
	}
	run := func(q request) {
		if busy {
			return
		}
		if q.Op == "reset" {
			partner = ""
		}
		q.Turn = strings.TrimSpace(turn.Text())
		q.User = user.Text()
		q.Pass = pass.Text()
		q.Lan = lan.Checked()
		busy = true
		info.SetText("Выполняется…")
		state.SetText("Подождите…")
		for _, b := range []*walk.PushButton{host, accept, reset, share, listen, adapter, copyBtn} {
			b.SetEnabled(false)
		}
		go func() {
			var e error
			if q.Op == "listen" {
				e = s.bindPort(q.Proto, q.Port, &q.Local)
				if e != nil {
					e = fmt.Errorf("Не удалось подключиться. Оставьте поле порта пустым для автоматического выбора. %w", e)
				}
			} else if q.Op == "share" {
				e = sharePorts(q)
			} else {
				e = action(q)
			}
			win.Synchronize(func() {
				busy = false
				if e == nil {
					if q.Op == "reset" || q.Op == "join" || q.Op == "answer" || q.Op == "host" {
						input.SetText("")
						oldMsg = ""
					}
					log(map[string]string{"reset": "Сеанс завершён", "join": "Ответ готов", "host": "Код готов", "answer": "Ответ принят", "unshare": "Порт закрыт", "share": "Доступ открыт", "listen": "Подключено через " + addr(q.Local), "adapter": "Адаптер включён"}[q.Op])
				} else {
					log(e.Error())
				}
				refresh()
				if e == nil && q.Op == "listen" {
					for i, text := range links {
						if text == linkText(key(q.Proto, q.Local), key(q.Proto, q.Port)) {
							bindings.SetCurrentIndex(i)
							break
						}
					}
					local.SetText("")
				}
				showTarget()
				if e != nil {
					alert(e.Error())
				}
			})
		}()
	}
	page := func(name string, c ...Widget) TabPage {
		return TabPage{Background: SolidColorBrush{Color: walk.RGB(241, 246, 251)}, Title: "   " + name + "   ", Layout: VBox{Margins: Margins{Left: 18, Top: 16, Right: 18, Bottom: 16}, Spacing: 10}, Children: c}
	}
	hostB := button("Создать приглашение", func() { run(request{Op: "host"}) })
	hostB.AssignTo = &host
	acceptB := button("Создать ответ", func() {
		op := "join"
		if role == "host" {
			op = "answer"
		}
		run(request{Op: op, Code: strings.Join(strings.Fields(input.Text()), "")})
	})
	acceptB.AssignTo = &accept
	copyB := button("Скопировать мой код", func() { copyText(output.Text()) })
	copyB.AssignTo = &copyBtn
	resetB := button("Отключиться", func() { run(request{Op: "reset"}) })
	resetB.AssignTo = &reset
	shareB := button("Открыть", func() {
		p := "tcp"
		if proto.CurrentIndex() == 1 {
			p = "udp"
		}
		run(request{Op: "share", Code: port.Text(), Proto: p})
	})
	shareB.AssignTo = &share
	listenB := button("Подключить", func() {
		i := remote.CurrentIndex()
		if i < 0 || i >= len(services) {
			return
		}
		k := strings.Split(services[i], "/")
		n, _ := strconv.Atoi(k[1])
		chosen := number(local)
		if strings.TrimSpace(local.Text()) != "" && !valid(k[0], chosen) {
			alert("Введите порт от 1 до 65535 или оставьте поле пустым.")
			return
		}
		run(request{Op: "listen", Proto: k[0], Port: n, Local: chosen})
	})
	listenB.AssignTo = &listen
	adapterB := button("Включить адаптер", func() {
		if walk.MsgBox(win, "Виртуальная сеть", "Друг получит доступ к службам на вашем виртуальном IP, которые разрешены брандмауэром. Продолжить?", walk.MsgBoxYesNo|walk.MsgBoxIconWarning) == walk.DlgCmdYes {
			run(request{Op: "adapter"})
		}
	})
	adapterB.AssignTo = &adapter
	revoke := button("Закрыть выбранный", func() {
		i := mine.CurrentIndex()
		if i < 0 || i >= len(yours) {
			return
		}
		k := strings.Split(yours[i], "/")
		n, _ := strconv.Atoi(k[1])
		run(request{Op: "unshare", Proto: k[0], Port: n})
	})
	revoke.AssignTo = &rev
	check := func() {
		if checking {
			return
		}
		checking = true
		updateStatus.SetText("Проверяю GitHub…")
		go func() {
			r, err := latest()
			win.Synchronize(func() {
				checking = false
				if err != nil {
					updateStatus.SetText("GitHub недоступен. Повторите проверку позже.")
					return
				}
				if !newer(r.Tag, version) {
					updateStatus.SetText("Установлена актуальная версия")
					return
				}
				if _, err = r.binary(); err != nil {
					updateStatus.SetText("Релиз ещё собирается")
					return
				}
				available = r
				upd.SetText("Обновить до " + r.Tag)
				upd.SetVisible(true)
				updateStatus.SetText("Доступна версия " + r.Tag)
			})
		}()
	}
	upgrade := button("Обновить", func() {
		if busy || checking {
			return
		}
		if s != nil {
			alert("Сначала отключитесь от друга.")
			return
		}
		if walk.MsgBox(win, "CraftLink", "Скачать "+available.Tag+" с GitHub и перезапустить приложение?", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
			return
		}
		busy = true
		checking = true
		upd.SetEnabled(false)
		log("Загружаю и проверяю обновление…")
		go func() {
			e := install(available)
			win.Synchronize(func() {
				if e == nil {
					win.Close()
					return
				}
				busy = false
				checking = false
				upd.SetEnabled(true)
				log("Не удалось обновить приложение")
				alert(e.Error())
			})
		}()
	})
	upgrade.AssignTo = &upd
	upgrade.Visible = false
	panel := func(color walk.Color, c ...Widget) Composite {
		return Composite{Background: SolidColorBrush{Color: color}, Layout: VBox{Margins: Margins{Left: 16, Right: 16, Top: 12, Bottom: 12}, Spacing: 8}, Children: c}
	}
	accent := func(t string) Label {
		return Label{Text: t, TextColor: walk.RGB(12, 101, 114), Font: Font{Family: "Segoe UI", PointSize: 11, Bold: true}}
	}
	cloud := walk.RGB(255, 255, 255)
	mint := walk.RGB(218, 247, 241)
	nav := GradientComposite{Color1: walk.RGB(17, 30, 62), Color2: walk.RGB(17, 96, 114), Layout: HBox{Margins: Margins{Left: 22, Right: 18, Top: 17, Bottom: 17}, Spacing: 14}, Children: []Widget{
		Label{Text: "CraftLink", TextColor: cloud, Font: Font{Family: "Segoe UI", PointSize: 21, Bold: true}},
		Label{Text: version, TextColor: walk.RGB(114, 240, 217)}, HSpacer{}, Label{AssignTo: &state, TextColor: cloud, Font: Font{Family: "Segoe UI", PointSize: 10, Bold: true}}, upgrade, resetB}}
	copyAddress := button("Копировать IP и порт", func() { copyText(selected()) })
	copyAddress.AssignTo = &copyAddr
	mono := Font{Family: "Consolas", PointSize: 12}
	contacts, loadError := readBook()
	var me, joinField *walk.LineEdit
	var channel *walk.ComboBox
	var directory *walk.ListBox
	var invitation, progress *walk.Label
	var create, enter, paste, reconnect, forget, cancelBtn, copyShort *walk.PushButton
	var cancel context.CancelFunc
	var invite string
	var until time.Time
	redrawBook := func() {
		names := []string{}
		for _, c := range contacts.Friends {
			names = append(names, "  "+c.Name+"      ·      "+contactID(c.Secret))
		}
		if len(names) == 0 {
			names = append(names, "  Здесь появится друг после первого подключения")
		}
		directory.SetModel(names)
		if len(contacts.Friends) > 0 {
			directory.SetCurrentIndex(0)
		} else {
			directory.SetCurrentIndex(-1)
		}
	}
	friendControls = func() {
		free := !busy && s == nil
		for _, b := range []*walk.PushButton{create, enter, paste} {
			b.SetEnabled(free)
		}
		me.SetEnabled(free)
		channel.SetEnabled(free)
		joinField.SetEnabled(free)
		reconnect.SetEnabled(free && len(contacts.Friends) > 0)
		forget.SetEnabled(free && len(contacts.Friends) > 0)
		copyShort.SetEnabled(cancel != nil && invite != "")
		cancelBtn.SetEnabled(cancel != nil)
		if cancel == nil {
			invitation.SetText("Код на 5 минут")
			if s != nil && partner != "" {
				progress.SetText("В сети с вами   •   " + partner)
			} else {
				progress.SetText("Отправьте код лично. Запрос нужно подтвердить.")
			}
		} else if invite != "" {
			invitation.SetText(prettyCode(invite))
		}
	}
	begin := func(c contact, saved bool) {
		if busy || s != nil {
			return
		}
		servers, e := iceConfig(request{Turn: strings.TrimSpace(turn.Text()), User: user.Text(), Pass: pass.Text(), Lan: lan.Checked()})
		if e != nil {
			alert(e.Error())
			return
		}
		name := nickname(me.Text())
		me.SetText(name)
		if loadError != nil {
			alert("Список друзей не читается. Продолжим без сохранения.")
		}
		busy = true
		until = time.Now().Add(5 * time.Minute)
		ctx, stop := context.WithDeadline(context.Background(), until)
		cancel = stop
		if c.Host && !saved {
			invite = c.Secret
			copyText(prettyCode(invite))
		}
		friendControls()
		state.SetText("Ожидание")
		progress.SetText("Готовим соединение…")
		if invite != "" {
			progress.SetText("Код готов. Скопируйте его и отправьте другу.")
		}
		for _, b := range []*walk.PushButton{host, accept, copyBtn, reset} {
			b.SetEnabled(false)
		}
		task := pairing{Live: channel.CurrentIndex() == 0, contact: c, Me: name, Saved: saved, Servers: servers,
			Note: func(note string) {
				win.Synchronize(func() {
					if ctx.Err() == nil {
						progress.SetText(note)
						log(note)
					}
				})
			},
			Confirm: func(n string) bool {
				ch := make(chan bool, 1)
				win.Synchronize(func() {
					if ctx.Err() != nil {
						return
					}
					prompt := n + " хочет подключиться. Разрешить?\n\nПодтверждайте только ожидаемый запрос. Имя задаёт сам пользователь."
					if saved {
						prompt = "Сохранённый друг " + c.Name + " хочет подключиться. Разрешить?"
					}
					ch <- walk.MsgBox(win, "Запрос дружбы", prompt, walk.MsgBoxYesNo|walk.MsgBoxIconQuestion|walk.MsgBoxDefButton2) == walk.DlgCmdYes
				})
				select {
				case <-ctx.Done():
					return false
				case ok := <-ch:
					return ok
				}
			}}
		go func() {
			p, friend, e := task.connect(ctx)
			win.Synchronize(func() {
				cause := ctx.Err()
				stop()
				busy = false
				cancel = nil
				invite = ""
				joinField.SetText("")
				if cause != nil && p != nil {
					p.stop()
					p = nil
				}
				if p != nil {
					s = p
					role = "friends"
					partner = friend.Name
					if loadError == nil {
						contacts.Me = name
						if !saved {
							contacts.Friends = append([]contact{friend}, contacts.Friends...)
						}
						if err := contacts.save(); err != nil {
							alert("Связь установлена, но Windows не сохранила контакт.")
						}
						redrawBook()
					}
				} else if cause == context.Canceled {
					log("Поиск отменён")
				} else if cause != nil {
					alert("Время вышло. Создайте новый код или повторите подключение.")
				} else if e != nil {
					refresh()
					log(e.Error())
					var failure *relayFailure
					if errors.As(e, &failure) || errors.Is(e, errChannels) {
						if walk.MsgBox(win, "Сервис приглашений недоступен", e.Error()+"\n\nПерейти на вкладку «Вручную»? Там вы с другом сможете обменяться длинными кодами без сервисов приглашений.", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) == walk.DlgCmdYes {
							tabs.SetCurrentIndex(2)
						}
					} else {
						alert(e.Error())
					}
					return
				}
				refresh()
			})
		}()
	}
	add := button("Пригласить друга", func() { begin(contact{Secret: token(10), Host: true}, false) })
	add.AssignTo = &create
	cp := button("Копировать", func() {
		if invite != "" {
			copyText(prettyCode(invite))
		}
	})
	cp.AssignTo = &copyShort
	join := func() {
		v, e := shortCode(joinField.Text())
		if e != nil {
			alert(e.Error())
			return
		}
		begin(contact{Secret: v}, false)
	}
	submit := button("Войти", join)
	submit.AssignTo = &enter
	clip := button("Вставить и войти", func() {
		v, e := walk.Clipboard().Text()
		if e != nil {
			alert("Не удалось прочитать буфер обмена")
			return
		}
		joinField.SetText(v)
		join()
	})
	clip.AssignTo = &paste
	again := button("Подключиться", func() {
		i := directory.CurrentIndex()
		if i >= 0 && i < len(contacts.Friends) {
			begin(contacts.Friends[i], true)
		}
	})
	again.AssignTo = &reconnect
	remove := button("Удалить", func() {
		i := directory.CurrentIndex()
		if i < 0 || i >= len(contacts.Friends) {
			return
		}
		if walk.MsgBox(win, "Удалить друга", "Удалить "+contacts.Friends[i].Name+" из списка на этом ПК?", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
			return
		}
		contacts.Friends = append(contacts.Friends[:i], contacts.Friends[i+1:]...)
		if err := contacts.save(); err != nil {
			alert(err.Error())
		}
		redrawBook()
		friendControls()
	})
	remove.AssignTo = &forget
	abort := button("Отменить", func() {
		if cancel != nil {
			cancel()
			cancelBtn.SetEnabled(false)
			progress.SetText("Завершаем…")
		}
	})
	abort.AssignTo = &cancelBtn
	friendsPage := page("Друзья",
		panel(mint, row(title("Играть вместе"), HSpacer{}, Label{Text: "Моё имя"}, LineEdit{AssignTo: &me, Text: contacts.Me, CueBanner: "Игрок", MaxLength: 22, MinSize: Size{Width: 190}, MaxSize: Size{Width: 200}}),
			row(Label{AssignTo: &progress}, HSpacer{}, abort)),
		row(panel(cloud, accent("Пригласить друга"),
			Label{AssignTo: &invitation, Font: Font{Family: "Consolas", PointSize: 17, Bold: true}, TextColor: walk.RGB(19, 63, 93), MinSize: Size{Width: 315, Height: 36}},
			row(add, cp)),
			panel(cloud, accent("Есть приглашение?"), LineEdit{AssignTo: &joinField, Font: mono, CueBanner: "XXXX-XXXX-XXXX-XXXX", MaxLength: 64, MinSize: Size{Width: 315, Height: 36}}, row(clip, submit))),
		panel(cloud, row(accent("Мои друзья"), HSpacer{}, again, remove),
			ListBox{AssignTo: &directory, MinSize: Size{Height: 70}, Font: Font{Family: "Segoe UI", PointSize: 11}},
			Label{Text: "В следующий раз оба выберите друг друга и нажмите «Подключиться»."}),
		row(Label{Text: "Канал"}, ComboBox{AssignTo: &channel, Model: []string{"Авто · EMQX + HiveMQ", "ntfy.sh · совместимость"}, CurrentIndex: 0, MinSize: Size{Width: 225}}, Label{Text: "Выберите одинаковый режим на обоих ПК."}, HSpacer{}))

	ui := MainWindow{AssignTo: &win, Title: "CraftLink   /   " + version + "", Size: Size{Width: 940, Height: 730}, MinSize: Size{Width: 810, Height: 635}, Font: Font{Family: "Segoe UI", PointSize: 10}, Layout: VBox{Margins: Margins{Left: 20, Top: 16, Right: 20, Bottom: 16}, Spacing: 12}, Children: []Widget{
		nav,
		TabWidget{AssignTo: &tabs, Pages: []TabPage{
			friendsPage,
			page("Порты",
				panel(mint, accent("Адрес для игры или браузера на этом ПК"),
					row(Label{AssignTo: &target, Font: Font{Family: "Consolas", PointSize: 19, Bold: true}, TextColor: walk.RGB(17, 45, 75)}, HSpacer{}, copyAddress),
					ListBox{AssignTo: &bindings, Font: mono, MinSize: Size{Height: 60}, OnCurrentIndexChanged: showTarget}),
				row(panel(cloud, row(accent("Мои сервисы"), HSpacer{}, button("Java 25565", func() { proto.SetCurrentIndex(0); port.SetText("25565") })), Label{Text: "Запустите сервер и введите его порт."},
					row(ComboBox{AssignTo: &proto, Model: []string{"TCP", "UDP"}, CurrentIndex: 0}, LineEdit{AssignTo: &port, CueBanner: "3000, 5173, 25565"}, shareB),
					ListBox{AssignTo: &mine, Font: mono, MinSize: Size{Width: 305, Height: 86}}, revoke),
					panel(cloud, row(accent("Сервисы на ПК друга"), HSpacer{}, Label{MinSize: Size{Height: 32}, Text: ""}), Label{Text: "Выберите адрес из списка ниже."},
						row(Label{Text: "Порт на моём ПК"}, LineEdit{AssignTo: &local, CueBanner: "Авто"}),
						ListBox{AssignTo: &remote, Font: mono, MinSize: Size{Width: 305, Height: 86}, OnCurrentIndexChanged: func() {
							if local != nil {
								local.SetText("")
							}
						}}, listenB)),
				Label{Text: "Порт на моём ПК можно оставить пустым. CraftLink подберёт свободный и покажет адрес сверху."}),
			page("Вручную", panel(mint, row(title("Ручной обмен кодами"), HSpacer{}), Label{AssignTo: &step}), panel(cloud, accent("01    /    Приглашение или ответ друга"),
				row(hostB, HSpacer{}, button("Вставить код", func() {
					if input.Enabled() {
						if t, e := walk.Clipboard().Text(); e == nil {
							input.SetText(t)
						}
					}
				}), acceptB),
				TextEdit{AssignTo: &input, MinSize: Size{Height: 65}, VScroll: true}), panel(cloud,
				row(accent("02    /    Мой код для отправки"), HSpacer{}, copyB), TextEdit{AssignTo: &output, ReadOnly: true, VScroll: true, MinSize: Size{Height: 65}}),
				Label{Text: "Коды содержат сетевые адреса. Передавайте их только другу в личной переписке."}),
			page("Сеть", title("Виртуальная сеть IPv4"), Label{AssignTo: &network}, row(adapterB, HSpacer{}),
				Label{Text: "Экспериментальный режим для игр с прямым подключением по IP."},
				Label{Text: "1. Оба запустите CraftLink от администратора. DLL извлечётся автоматически."},
				Label{Text: "2. Обменяйтесь кодами и включите адаптер на обоих ПК."},
				Label{Text: "3. В игре введите IP друга и порт сервера. Автопоиск по сети не поддерживается."},
				Label{Text: "Для одного сайта достаточно вкладки «Порты»."}, VSpacer{}),
			page("Настройки", title("Поиск пути соединения"), CheckBox{AssignTo: &lan, Text: "Отключить Google STUN для игры в одной локальной сети"},
				Label{Text: "По умолчанию STUN определяет внешний адрес."},
				Label{Text: "Если прямое соединение не проходит, укажите свой TURN до обмена кодами."},
				Label{Text: "Адрес TURN, например turn:server:3478"}, LineEdit{AssignTo: &turn}, Label{Text: "Имя пользователя"}, LineEdit{AssignTo: &user}, Label{Text: "Пароль"}, LineEdit{AssignTo: &pass, PasswordMode: true}, Label{Text: "Настройки действуют до выхода из программы."}, VSpacer{}),
			page("Обновления", panel(mint, title("CraftLink   "+version), Label{AssignTo: &updateStatus}, row(button("Проверить обновления", check), HSpacer{})),
				Label{Text: "Проверка GitHub при запуске и каждые 5 минут. Установка только по кнопке."},
				Label{Text: "Исходный код и релизы    /    github.com/blackcago/CraftLink"},
				accent("Лицензии"), TextEdit{ReadOnly: true, VScroll: true, Text: licenseText()}),
			page("Журнал", title("События сеанса"), TextEdit{AssignTo: &history, VScroll: true, ReadOnly: true}, row(button("Очистить", func() { history.SetText("") }), HSpacer{})),
		}},
		Label{AssignTo: &info, TextColor: walk.RGB(14, 101, 93)},
	}}
	if err := ui.Create(); err != nil {
		walk.MsgBox(nil, "CraftLink", err.Error(), walk.MsgBoxIconError)
		return
	}
	for i := 1; i < 20; i++ {
		if icon, e := walk.NewIconFromResourceId(i); e == nil {
			win.SetIcon(icon)
			break
		}
	}
	redrawBook()
	refresh()
	showTarget()
	check()
	go func() {
		for range time.Tick(5 * time.Minute) {
			win.Synchronize(check)
		}
	}()
	go func() {
		for range time.Tick(time.Second) {
			win.Synchronize(func() {
				if cancel != nil {
					left := int(time.Until(until).Seconds())
					if left < 0 {
						left = 0
					}
					state.SetText(fmt.Sprintf("Ожидание   %02d:%02d", left/60, left%60))
				}
				refresh()
			})
		}
	}()
	win.Run()
	if !busy && s != nil {
		s.stop()
	}
}

func licenseText() string {
	a, _ := notices.ReadFile("Wintun-LICENSE.txt")
	b, _ := notices.ReadFile("LICENSES.txt")
	return string(a) + "\r\n" + strings.ReplaceAll(string(b), "\n", "\r\n")
}

// Package server is the SCIS SSH front door: only registered terminal keys
// get in, each key maps to one terminal ID, and every session needs a PTY.
package server

import (
	"bufio"
	"fmt"
	"log"

	"github.com/gliderlabs/ssh"
	"github.com/matomc72/scis/internal/app"
	"github.com/matomc72/scis/internal/store"
	gossh "golang.org/x/crypto/ssh"
)

type termKey struct{}

// New builds the SSH server. There is no password or keyboard-interactive
// auth at the SSH layer (the SCIS logon screen is the person's sign-in), and
// no port forwarding, agent forwarding or subsystems (no SFTP).
func New(addr string, st *store.Store, cfg app.Config, signer gossh.Signer) *ssh.Server {
	srv := &ssh.Server{
		Addr: addr,
		// Unknown keys are refused and logged so an admin can register the device.
		PublicKeyHandler: func(sctx ssh.Context, key ssh.PublicKey) bool {
			fp := gossh.FingerprintSHA256(key)
			t, err := st.TerminalByFingerprint(sctx, fp)
			if err != nil || !t.Active {
				log.Printf("refused key %s from %s (user %q): not a registered terminal", fp, sctx.RemoteAddr(), sctx.User())
				return false
			}
			sctx.SetValue(termKey{}, t.ID)
			return true
		},
		Handler: func(sess ssh.Session) {
			id, _ := sess.Context().Value(termKey{}).(string)
			t, err := st.Terminal(sess.Context(), id)
			if err != nil {
				fmt.Fprintln(sess, "TERMINAL NOT REGISTERED")
				sess.Exit(1)
				return
			}
			pty, winCh, isPty := sess.Pty()
			if !isPty {
				fmt.Fprintln(sess, "SCIS NEEDS A TERMINAL. CONNECT WITH: ssh -t")
				sess.Exit(1)
				return
			}
			go func() {
				for range winCh {
				}
			}()
			if pty.Window.Width < 80 || pty.Window.Height < 24 {
				fmt.Fprintf(sess, "\r\nSCIS NEEDS AN 80x24 SCREEN (THIS ONE IS %dx%d). PRESS ENTER TO CONTINUE ANYWAY.\r\n",
					pty.Window.Width, pty.Window.Height)
				bufio.NewReader(sess).ReadString('\r')
			}
			log.Printf("%s connected from %s", t.ID, sess.RemoteAddr())
			if err := app.Run(sess.Context(), cfg, t, sess, sess); err != nil {
				log.Printf("%s: %v", t.ID, err)
			}
			log.Printf("%s disconnected", t.ID)
			sess.Exit(0)
		},
	}
	srv.AddHostKey(signer)
	return srv
}

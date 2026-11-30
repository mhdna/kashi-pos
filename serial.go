package main

import (
	"kashi-pos/internal/printing"
	"time"

	"go.bug.st/serial"
)

func (a *App) ListSerialPorts() ([]string, error) {
	ports, err := serial.GetPortsList()
	if err != nil {
		return nil, err
	}
	if ports == nil {
		return []string{}, nil
	}
	return ports, nil
}

func (a *App) ListPrinters() ([]string, error) {
	return printing.ListPrinters()
}

func (a *App) WriteToScreen(port string, message string) error {
	mode := &serial.Mode{BaudRate: 2400}
	p, err := serial.Open(port, mode)
	if err != nil {
		return err
	}
	defer p.Close()

	_, _ = p.Write([]byte{0x1B, 0x40})
	time.Sleep(50 * time.Millisecond)
	_, err = p.Write([]byte(message))
	return err
}

func (a *App) ClearScreen(port string) error {
	mode := &serial.Mode{BaudRate: 2400}
	p, err := serial.Open(port, mode)
	if err != nil {
		return err
	}
	defer p.Close()

	_, _ = p.Write([]byte{0x1B, 0x40})
	return nil
}

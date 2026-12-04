package cmd

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/exodushost/exodus/internal/core"
)

func catalogCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "catalog",
		Short: "Регионы, образы, тарифы и цены",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			cat, err := s.API.Catalog(ctx)
			if err != nil {
				return core.Explain(err)
			}
			price, err := s.API.Pricing(ctx)
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), map[string]any{"catalog": cat, "pricing_per_month": price})
			}
			w := cmd.OutOrStdout()
			fmt.Fprintln(w, "Регионы:")
			rows := [][]string{{"  ID", "КОД", "ГОРОД", "СТРАНА", "ДОСТУПЕН"}}
			for _, r := range cat.Regions {
				avail := "нет"
				if r.Available {
					avail = "да"
				}
				rows = append(rows, []string{"  " + r.ID, r.Code, r.Name, r.Country, avail})
			}
			table(w, rows)
			fmt.Fprintln(w, "\nОбразы:")
			rows = [][]string{{"  ID", "НАЗВАНИЕ", "РЕГИОНЫ"}}
			for _, im := range cat.Images {
				rows = append(rows, []string{"  " + im.ID, im.Name, strings.Join(im.Regions, ", ")})
			}
			table(w, rows)
			for _, t := range core.Tiers {
				rows = [][]string{{"  ТАРИФ", "CPU", "RAM", "ДИСК", "ПОРТ", "ТРАФИК", "₽/МЕС", ""}}
				for _, p := range cat.Plans {
					if p.Tier != t.ID {
						continue
					}
					note := ""
					if len(p.Regions) == 0 {
						note = "распродан"
					}
					rows = append(rows, []string{"  " + p.ID, core.CPULabel(p.VCPU, p.Dedicated),
						fmt.Sprintf("%d ГБ", p.RAMGB), fmt.Sprintf("%d ГБ", p.DiskGB), core.PortSpeed(p.NetMbps),
						fmt.Sprintf("%d ТБ", p.TrafficTB), rub(float64(p.PriceMonth)), note})
				}
				if len(rows) == 1 {
					continue
				}
				fmt.Fprintf(w, "\n%s: %s\n", t.Name, t.About)
				table(w, rows)
			}
			fmt.Fprintln(w, "\nТариф списывается почасово (1/720 цены в час), пока сервер существует.")
			fmt.Fprintln(w, "Трафик — исходящий за календарный месяц; сверх квоты порт 100 Мбит/с до 1-го числа.")
			fmt.Fprintf(w, "Дополнительный диск: %s за ГБ в месяц.\n", rub(price.VolumeGB))
			fmt.Fprintln(w, "Создать: exodus server create <имя> --plan <тариф>")
			return nil
		},
	}
}

func ints(list []int64) string {
	parts := make([]string, len(list))
	for i, v := range list {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return strings.Join(parts, ", ")
}

func balanceCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "balance",
		Short: "Баланс проекта и расход",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			b, err := s.API.Billing(cmd.Context())
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), b)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Баланс: %s\nРасход: %s в час, ~%s в месяц\n", rub(b.Balance), rub(b.Hourly), rub(b.Monthly))
			if b.Hourly > 0 && b.Balance > 0 {
				fmt.Fprintf(w, "Хватит примерно на %.0f ч\n", b.Balance/b.Hourly)
			}
			if b.Suspended {
				fmt.Fprintln(w, "Баланс отрицательный: серверы остановлены. Пополнить: https://exodus.host/panel/billing")
			}
			return nil
		},
	}
}

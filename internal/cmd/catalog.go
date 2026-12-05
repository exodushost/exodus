package cmd

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/exodushost/exodus/internal/core"
	"github.com/exodushost/exodus/internal/i18n"
)

func catalogCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "catalog",
		Short: i18n.T("Регионы, образы, тарифы и цены", "Regions, images, plans and prices"),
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
			fmt.Fprintln(w, i18n.T("Регионы:", "Regions:"))
			rows := [][]string{{"  ID", i18n.T("КОД", "CODE"), i18n.T("ГОРОД", "CITY"), i18n.T("СТРАНА", "COUNTRY"), i18n.T("ДОСТУПЕН", "AVAILABLE")}}
			for _, r := range cat.Regions {
				avail := i18n.T("нет", "no")
				if r.Available {
					avail = i18n.T("да", "yes")
				}
				rows = append(rows, []string{"  " + r.ID, r.Code, r.Name, r.Country, avail})
			}
			table(w, rows)
			fmt.Fprintln(w, i18n.T("\nОбразы:", "\nImages:"))
			rows = [][]string{{"  ID", i18n.T("НАЗВАНИЕ", "NAME"), i18n.T("РЕГИОНЫ", "REGIONS")}}
			for _, im := range cat.Images {
				rows = append(rows, []string{"  " + im.ID, im.Name, strings.Join(im.Regions, ", ")})
			}
			table(w, rows)
			for _, t := range core.Tiers {
				rows = [][]string{{i18n.T("  ТАРИФ", "  PLAN"), "CPU", "RAM", i18n.T("ДИСК", "DISK"), i18n.T("ПОРТ", "PORT"), i18n.T("ТРАФИК", "TRAFFIC"), i18n.T("₽/МЕС", "₽/MO"), ""}}
				for _, p := range cat.Plans {
					if p.Tier != t.ID {
						continue
					}
					note := ""
					if len(p.Regions) == 0 {
						note = i18n.T("распродан", "sold out")
					}
					rows = append(rows, []string{"  " + p.ID, core.CPULabel(p.VCPU, p.Dedicated),
						fmt.Sprintf(i18n.T("%d ГБ", "%d GB"), p.RAMGB), fmt.Sprintf(i18n.T("%d ГБ", "%d GB"), p.DiskGB), core.PortSpeed(p.NetMbps),
						fmt.Sprintf(i18n.T("%d ТБ", "%d TB"), p.TrafficTB), rub(float64(p.PriceMonth)), note})
				}
				if len(rows) == 1 {
					continue
				}
				fmt.Fprintf(w, "\n%s: %s\n", t.Name, i18n.T(t.AboutRu, t.AboutEn))
				table(w, rows)
			}
			fmt.Fprintln(w, i18n.T("\nТариф списывается почасово (1/720 цены в час), пока сервер существует.", "\nA plan is billed by the hour (1/720 of its price per hour) for as long as the server exists."))
			fmt.Fprintln(w, i18n.T("Трафик — исходящий за календарный месяц; сверх квоты порт 100 Мбит/с до 1-го числа.", "Traffic is outbound, per calendar month; over the quota the port is 100 Mbit/s until the 1st."))
			fmt.Fprintf(w, i18n.T("Дополнительный диск: %s за ГБ в месяц.\n", "Extra disk: %s per GB a month.\n"), rub(price.VolumeGB))
			fmt.Fprintln(w, i18n.T("Создать: exodus server create <имя> --plan <тариф>", "Create: exodus server create <name> --plan <plan>"))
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
		Short: i18n.T("Баланс проекта и расход", "Project balance and spending"),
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
			fmt.Fprintf(w, i18n.T("Баланс: %s\nРасход: %s в час, ~%s в месяц\n", "Balance: %s\nSpending: %s per hour, ~%s per month\n"), rub(b.Balance), rub(b.Hourly), rub(b.Monthly))
			if b.Hourly > 0 && b.Balance > 0 {
				fmt.Fprintf(w, i18n.T("Хватит примерно на %.0f ч\n", "Enough for about %.0f h\n"), b.Balance/b.Hourly)
			}
			if b.Suspended {
				fmt.Fprintln(w, i18n.T("Баланс отрицательный: серверы остановлены. Пополнить: https://exodus.host/panel/billing", "The balance is negative: servers are stopped. Top up: https://exodus.host/panel/billing"))
			}
			return nil
		},
	}
}

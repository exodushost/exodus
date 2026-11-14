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
		Short: "Регионы, образы, размеры и цены",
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
			fmt.Fprintln(w, "\nРазмеры (--size vCPU/RAM/диск):")
			fmt.Fprintf(w, "  vCPU:      %s\n", ints(cat.VCPUOptions))
			fmt.Fprintf(w, "  RAM, ГБ:   %s\n", ints(cat.RAMGBOptions))
			fmt.Fprintf(w, "  Диск, ГБ:  от %d до %d, шаг %d\n", cat.DiskGB.Min, cat.DiskGB.Max, cat.DiskGB.Step)
			fmt.Fprintln(w, "\nЦены в месяц (списываются почасово, 1/720 в час):")
			fmt.Fprintf(w, "  vCPU %s · 1 ГБ RAM %s · 1 ГБ диска %s · 1 ГБ доп. диска %s\n",
				rub(price.VCPU), rub(price.RAMGB), rub(price.DiskGB), rub(price.VolumeGB))
			fmt.Fprintln(w, "  Выключенный сервер оплачивает только диск.")
			fmt.Fprintf(w, "  Например, 1/1/20: %s/мес, 2/4/40: %s/мес\n",
				rub(price.ServerMonthly(1, 1, 20)), rub(price.ServerMonthly(2, 4, 40)))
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

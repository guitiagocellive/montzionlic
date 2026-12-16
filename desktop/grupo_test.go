package main

import (
	"math"
	"testing"
	"time"
)

func TestDistribuirReducao(t *testing.T) {
	itens := []linhaGrupo{
		{Numero: 1, Quantidade: 60, Nosso: 160.53, Minimo: 150, Passo: 0.01},
		{Numero: 2, Quantidade: 15, Nosso: 161.50, Minimo: 160, Passo: 0.01},
		{Numero: 3, Quantidade: 30, Nosso: 305.00, Minimo: 290, Passo: 0.01},
	}
	// Baixar R$ 100 no grupo: só o item com mais folga (item 1), 1,67 por unidade.
	l, b := distribuirReducao(itens, 100, false)
	if len(l) != 1 || l[0].Numero != 1 || l[0].Valor != 158.86 || math.Abs(b-100.2) > 1e-6 {
		t.Errorf("R$ 100: item 1 a 158,86 (baixou 100,20), veio %+v %.2f", l, b)
	}
	// Baixar R$ 1.000: item 1 vai ao mínimo (631,80) e o resto (368,20) sai do item 3: 12,28 por unidade.
	l, b = distribuirReducao(itens, 1000, false)
	if len(l) != 2 || l[0] != (lanceGrupo{1, 150}) || l[1] != (lanceGrupo{3, 292.72}) || b < 1000-1e-6 {
		t.Errorf("R$ 1.000: item 1 a 150 e item 3 a 292,72, veio %+v %.2f", l, b)
	}
	// Desconto do item (R$ 5 por unidade) vale mesmo quando precisa de menos.
	itens[0].Desconto = 5
	l, _ = distribuirReducao(itens, 10, false)
	if len(l) != 1 || l[0].Valor != 155.53 {
		t.Errorf("com desconto de R$ 5 no item 1: 155,53, veio %+v", l)
	}
	// Todos no mínimo: nenhum lance.
	if l, _ := distribuirReducao([]linhaGrupo{{Numero: 1, Quantidade: 2, Nosso: 10, Minimo: 10, Passo: 0.01}}, 5, false); len(l) != 0 {
		t.Errorf("no mínimo: sem lance, veio %+v", l)
	}
}

func TestSubitensDoGrupo(t *testing.T) {
	m := &motor{config: map[string]configItem{}, mensagens: map[string]mensagemItem{}}
	c := &compraMotor{chave: "20033806001152026", itens: map[int]*itemMotor{}}
	agora := time.Now()
	// Item comum continua item; subitem de grupo desconhecido não vira item solto.
	if k := m.mesclar(c, map[string]any{"numero": 5.0, "fase": "LA"}, agora); k != "20033806001152026:5" || c.itens[5] == nil {
		t.Fatalf("item comum: %q", k)
	}
	if k := m.mesclar(c, map[string]any{"numero": 1.0, "isSubItem": true}, agora); k != "" || c.itens[1] != nil {
		t.Errorf("subitem sem grupo conhecido não vira item solto: %q", k)
	}
	c.subGrupo = map[int]int{1: -1}
	if k := m.mesclar(c, map[string]any{"numero": 1.0, "melhorValorFornecedor": map[string]any{"valorInformado": 160.53}, "quantidade": 60.0}, agora); k != "20033806001152026:-1" {
		t.Errorf("aviso do subitem reavalia o grupo: %q", k)
	}
	if c.itens[1] != nil || c.subitens[-1][1] == nil {
		t.Error("subitem guardado no grupo, não como item")
	}
	p := subitensPainel(c, -1, "LA")
	if len(p) != 1 || p[0]["nossoUnitario"] != 160.53 || p[0]["quantidadeGrupo"] != 60.0 || p[0]["fase"] != "LA" {
		t.Errorf("painel do subitem: %+v", p)
	}
}

func TestDeduzirQuantidadesDoDiagnostico(t *testing.T) {
	// Grupo real: item 1 a R$ 517 (melhor 388), item 2 a R$ 7.750 (melhor 5.900); nosso total 64.620, melhor 48.580.
	q := deduzirQuantidades([]float64{517, 7750}, []float64{388, 5900}, 64620, 48580)
	if len(q) != 2 || q[0] != 110 || q[1] != 1 {
		t.Fatalf("quantidades = %v, queria [110 1]", q)
	}
	// Somos o melhor (valores proporcionais): não dá para separar.
	if q := deduzirQuantidades([]float64{517, 7750}, []float64{517, 7750}, 64620, 64620); q != nil {
		t.Fatalf("esperava nil, veio %v", q)
	}
	// Melhor total de outra empresa que não bate: não inventa.
	if q := deduzirQuantidades([]float64{517, 7750}, []float64{388, 5900}, 64620, 48000); q != nil {
		t.Fatalf("esperava nil, veio %v", q)
	}
	if q := deduzirQuantidades([]float64{12.5}, []float64{10}, 125, 100); len(q) != 1 || q[0] != 10 {
		t.Fatalf("um item: %v", q)
	}
}

func TestQuantidadesGrupoSemQuantidadeNaSala(t *testing.T) {
	m := &motor{}
	c := &compraMotor{chave: "c", subitens: map[int]map[int]*subitemMotor{-1: {
		1: {bruto: map[string]any{"melhorValorFornecedor": map[string]any{"valorCalculado": 517.0, "valorInformado": 517.0}, "melhorValorGeral": map[string]any{"valorCalculado": 388.0, "valorInformado": 388.0}}},
		2: {bruto: map[string]any{"melhorValorFornecedor": map[string]any{"valorCalculado": 7750.0, "valorInformado": 7750.0}, "melhorValorGeral": map[string]any{"valorCalculado": 5900.0, "valorInformado": 5900.0}}},
	}}}
	nosso, melhor := 64620.0, 48580.0
	q, motivo := m.quantidadesGrupo(c, -1, []int{1, 2}, estadoItem{Nosso: &nosso, Melhor: &melhor}, time.Now())
	if motivo != "" || q[1] != 110 || q[2] != 1 {
		t.Fatalf("q=%v motivo=%q", q, motivo)
	}
	// Guardada: depois de sermos o melhor (totais proporcionais) continua valendo.
	q, motivo = m.quantidadesGrupo(c, -1, []int{1, 2}, estadoItem{Nosso: &nosso, Melhor: &nosso}, time.Now())
	if motivo != "" || q[1] != 110 || q[2] != 1 {
		t.Fatalf("guardada: q=%v motivo=%q", q, motivo)
	}
	if p := subitensPainel(c, -1, "LA"); p[0]["quantidadeGrupo"] != 110.0 {
		t.Errorf("painel: %v", p[0]["quantidadeGrupo"])
	}
}

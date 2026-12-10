package blockchain

import (
	"testing"

	"btc-gateway/api/internal/bitcoin"
)

func TestConvertVerboseBlockExtractsTxInputsAndOutputs(t *testing.T) {
	blk := bitcoin.BlockVerbose{
		Hash:              "00000000000000000001",
		Height:            102,
		PreviousBlockHash: "00000000000000000000",
		Time:              1700000000,
		Tx: []bitcoin.VerboseTxEntry{
			{
				TxID:  "coinbase123",
				VSize: 110,
				Vin: []bitcoin.VerboseVin{
					{Coinbase: "036600"},
				},
				Vout: []bitcoin.VerboseVout{
					{
						N:     0,
						Value: 50.0,
						ScriptPubKey: bitcoin.ScriptPubKey{
							Hex:     "0014751e76e8199196d454941c45d1b3a323f1433bd6",
							Address: "bcrt1qw508d6qejxtdg4y5r3zarvary0c5xw7kygt080",
						},
					},
				},
			},
			{
				TxID:  "spend456",
				VSize: 141,
				Fee:   0.00000282,
				Vin: []bitcoin.VerboseVin{
					{
						TxID: "prevtx000",
						Vout: 0,
						PrevOut: &bitcoin.VerboseVout{
							Value: 0.5,
						},
					},
				},
				Vout: []bitcoin.VerboseVout{
					{
						N:     0,
						Value: 0.25,
						ScriptPubKey: bitcoin.ScriptPubKey{
							Hex:     "00140000000000000000000000000000000000000001",
							Address: "bcrt1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq380z6k",
						},
					},
				},
			},
		},
	}

	converted, err := convertVerboseBlock("regtest", blk)
	if err != nil {
		t.Fatalf("convertVerboseBlock: %v", err)
	}
	if converted.Height != 102 || len(converted.Txs) != 2 {
		t.Fatalf("unexpected converted block: %+v", converted)
	}
	if len(converted.Txs[0].Inputs) != 0 {
		t.Fatalf("expected coinbase input skipped, got %d", len(converted.Txs[0].Inputs))
	}
	if converted.Txs[1].FeeSats != 282 {
		t.Fatalf("expected fee 282 sats, got %d", converted.Txs[1].FeeSats)
	}
	if converted.Txs[1].Outputs[0].ValueSats != 25_000_000 {
		t.Fatalf("expected 25,000,000 sats, got %d", converted.Txs[1].Outputs[0].ValueSats)
	}
}

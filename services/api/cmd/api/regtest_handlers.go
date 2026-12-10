package main

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/blockchain"
)

func (s *Server) handleRegtestMine(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Network != "regtest" {
		writeError(w, http.StatusForbidden, "forbidden", "Regtest mining helper is strictly disabled outside regtest")
		return
	}
	var req struct {
		Blocks  int    `json:"blocks"`
		Address string `json:"address"`
	}
	_ = decodeJSON(r, &req)
	if req.Blocks <= 0 {
		req.Blocks = 1
	}
	if req.Blocks > 200 {
		req.Blocks = 200
	}

	targetAddr := strings.TrimSpace(req.Address)
	if targetAddr == "" {
		minerAddr, err := s.rpc.EnsureRegtestMinerWallet(r.Context(), s.cfg.RegtestMinerWallet)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "miner_wallet_error", err.Error())
			return
		}
		targetAddr = minerAddr
	} else if err := address.ValidateAddressForNetwork(targetAddr, "regtest"); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_regtest_address", err.Error())
		return
	}

	hashes, err := s.rpc.GenerateToAddress(r.Context(), req.Blocks, targetAddr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mine_failed", err.Error())
		return
	}

	scanner := blockchain.NewScanner(s.cfg.Network, s.rpc, s.repo, s.cfg.ZmqRawTxAddr, s.cfg.ZmqHashBlockAddr, 0, s.logger)
	_ = scanner.SyncToTip(r.Context())

	writeJSON(w, http.StatusOK, map[string]any{
		"blocks_mined": len(hashes),
		"block_hashes": hashes,
	})
}

func (s *Server) handleRegtestFaucet(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Network != "regtest" {
		writeError(w, http.StatusForbidden, "forbidden", "Regtest faucet is strictly disabled outside regtest")
		return
	}
	var req struct {
		Address    string `json:"address"`
		AmountBTC  string `json:"amount_btc"`
		MineBlocks int    `json:"mine_blocks"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := address.ValidateAddressForNetwork(req.Address, "regtest"); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_regtest_address", err.Error())
		return
	}
	if strings.TrimSpace(req.AmountBTC) == "" {
		req.AmountBTC = "0.05"
	}

	minerAddr, err := s.rpc.EnsureRegtestMinerWallet(r.Context(), s.cfg.RegtestMinerWallet)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "miner_wallet_error", err.Error())
		return
	}

	txid, err := s.rpc.SendToAddress(r.Context(), s.cfg.RegtestMinerWallet, strings.TrimSpace(req.Address), strings.TrimSpace(req.AmountBTC))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "faucet_send_failed", err.Error())
		return
	}

	scanner := blockchain.NewScanner(s.cfg.Network, s.rpc, s.repo, s.cfg.ZmqRawTxAddr, s.cfg.ZmqHashBlockAddr, 0, s.logger)
	if rawHexRes, err := s.rpc.Call(r.Context(), "", "getrawtransaction", txid, false); err == nil {
		var hexStr string
		if json.Unmarshal(rawHexRes, &hexStr) == nil && hexStr != "" {
			if rawBytes, dErr := hex.DecodeString(hexStr); dErr == nil {
				_ = scanner.ProcessRawTxBytes(r.Context(), rawBytes)
			}
		}
	}

	var minedHashes []string
	if req.MineBlocks > 0 {
		minedHashes, _ = s.rpc.GenerateToAddress(r.Context(), req.MineBlocks, minerAddr)
		_ = scanner.SyncToTip(r.Context())
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"txid":         txid,
		"mined_blocks": len(minedHashes),
	})
}

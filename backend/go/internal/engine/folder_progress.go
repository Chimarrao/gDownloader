package engine

import "time"

// rememberFolder atualiza a pasta na memória com os arquivos que esta
// tentativa vai baixar (já filtrados). O dest_path não muda: a retomada tem
// que continuar na pasta que o Add criou, mesmo se o título da API mudar.
func (s *Service) rememberFolder(id string, planned downloadPlan) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.items[id]
	if item == nil {
		return
	}
	item.IsFolder = true
	item.Size = planned.size
	item.Children = childrenOf(planned.files)
}

// reportFolder atualiza o total da pasta e o filho que está gravando agora.
// A velocidade da pasta só conta depois de 1 s e ignora os bytes que já
// estavam no disco (base), pelo mesmo motivo do arquivo único: senão a
// retomada aparece como centenas de MB/s.
func (s *Service) reportFolder(id string, got, total uint64, file plannedFile, childGot, childTotal uint64, started, childStarted time.Time, base uint64) {
	s.mu.Lock()
	current := s.items[id]
	if current == nil {
		s.mu.Unlock()
		return
	}
	current.BytesDownloaded = got
	current.Size = total
	elapsed := time.Since(started).Seconds()
	if elapsed >= 1 && got >= base {
		current.SpeedBps = uint64(float64(got-base) / elapsed)
		if total > got && current.SpeedBps > 0 {
			current.EtaSecs = (total - got) / current.SpeedBps
		}
	}
	stamp := nowUnix()
	current.LastProgressAt = &stamp
	applyChild(current, file, childGot, childTotal, childStarted)
	speed, eta := current.SpeedBps, current.EtaSecs
	packageID := current.PackageID
	s.mu.Unlock()
	childSpeed, childEta := childRate(childGot, childTotal, childStarted)
	s.publish(newFolderProgress(id, got, total, speed, eta, "downloading", packageID, file.name, folderChildPath(file), childGot, childTotal, childSpeed, childEta))
}

// folderChildPath manda o caminho relativo só quando ele difere do nome.
// Arquivo na raiz da pasta continua com child_path null, e a interface casa
// pelo filename. Subpasta precisa do path, senão dois nomes iguais se misturam.
func folderChildPath(file plannedFile) *string {
	if file.relPath == "" || file.relPath == file.name {
		return nil
	}
	path := file.relPath
	return &path
}

// applyChild grava o progresso no filho cujo sourceUrl é a página do arquivo.
// A interface também casa pelo nome quando o evento não traz child_path, e o
// Rust manda child_path nulo na lista do PixelDrain.
func applyChild(item *Item, file plannedFile, got, total uint64, started time.Time) {
	speed, eta := childRate(got, total, started)
	status := "downloading"
	if total > 0 && got >= total {
		status = "complete"
		speed = 0
		eta = 0
	}
	downloaded, childSpeed, childEta := got, speed, eta
	state := status
	for i := range item.Children {
		child := &item.Children[i]
		if child.SourceURL == nil || *child.SourceURL != file.pageURL {
			continue
		}
		child.BytesDownloaded = &downloaded
		child.SpeedBps = &childSpeed
		child.EtaSecs = &childEta
		child.Status = &state
		return
	}
}

// childRate calcula velocidade e ETA de um arquivo da pasta. Antes de 1 s
// devolve zero, para um arquivo pequeno não piscar uma velocidade absurda.
func childRate(got, total uint64, started time.Time) (uint64, uint64) {
	elapsed := time.Since(started).Seconds()
	if elapsed < 1 || got == 0 {
		return 0, 0
	}
	speed := uint64(float64(got) / elapsed)
	if speed == 0 || total <= got {
		return speed, 0
	}
	return speed, (total - got) / speed
}

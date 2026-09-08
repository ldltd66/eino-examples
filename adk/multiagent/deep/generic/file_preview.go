/*
 * Copyright 2025 CloudWeGo Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// 文件功能说明：
// 本文件为 deep 代理提供工作目录中文件的"预览"能力：
// - PreviewPath：并发预览目录下所有文件（最多 10 并发），
//   .xlsx 用 excelize 解析每个 sheet 的表头（第 1 行）、正文（最多 20 行）、
//   合并单元格信息；非 .xlsx 文件只记录路径。
// - getAllFiles：递归收集目录下所有非隐藏文件。
// - isHiddenFile：判断文件名是否以 '.' 开头（macOS/Unix 隐藏文件）。
//
// 数据结构：
// - PreviewFile：单个文件的预览，含路径与各 sheet 的预览；
// - SingleFilePreview：单个 sheet 的预览（表头、正文、合并单元格）；
// - ExcelCell：单元格地址与值。
//
// 依赖关系：
// - github.com/xuri/excelize/v2: Excel 读取
// - golang.org/x/sync/errgroup: 并发控制
package generic

import (
	"os"
	"path/filepath"

	"github.com/xuri/excelize/v2"
	"golang.org/x/sync/errgroup"
)

// PreviewFile 表示单个文件的预览信息
type PreviewFile struct {
	FilePath           string               `json:"file_path,omitempty" xml:"file_path"`
	SingleFilePreviews []*SingleFilePreview `json:"single_file_previews,omitempty" xml:"single_file_previews>single_file_preview"`
}

// SingleFilePreview 表示 Excel 单个 sheet 的预览：表头、正文、合并单元格
type SingleFilePreview struct {
	SheetName   string         `json:"sheet_name,omitempty" xml:"sheet_name"`
	Header      []*ExcelCell   `json:"header" xml:"header"`
	Content     [][]*ExcelCell `json:"content,omitempty" xml:"content"`
	MergedCells []*ExcelCell   `json:"merged_cells,omitempty" xml:"merged_cells>merged_cell"`
}

// ExcelCell 表示一个单元格：Address 为坐标（如 "B1:D1" 表范围，"B1" 表单格），
// Value 为单元格的文本值。
type ExcelCell struct {
	Address string `json:"address,omitempty" xml:"address"`
	Value   string `json:"value,omitempty" xml:"value"`
}

// PreviewPath 并发预览目录下所有文件（最多 10 并发）。
// .xlsx 文件解析 sheet/表头/正文/合并单元格；其他文件只记录路径。
func PreviewPath(path string) ([]*PreviewFile, error) {
	filePaths, err := getAllFiles(path)
	if err != nil {
		return nil, err
	}
	if len(filePaths) == 0 {
		return nil, nil
	}
	resp := make([]*PreviewFile, len(filePaths))
	eg := errgroup.Group{}
	eg.SetLimit(10)
	for i := range filePaths {
		idx := i
		fp := filePaths[idx]
		eg.Go(func() error {
			var (
				pf *PreviewFile
				e  error
			)
			if ext := filepath.Ext(fp); ext != ".xlsx" { // .xls 不支持
				pf = &PreviewFile{FilePath: fp}
			} else {
				pf, e = previewExcelDocument(path)
			}
			if e != nil {
				return e
			}
			resp[idx] = pf
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	return resp, nil
}

// getAllFiles 递归收集目录下所有非隐藏文件。
// 若路径是文件（非目录），直接返回该路径。
func getAllFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	if !info.IsDir() {
		if isHiddenFile(info.Name()) {
			return nil, nil
		}
		return []string{path}, nil
	}

	var files []string
	if err = filepath.Walk(path, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if isHiddenFile(info.Name()) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.IsDir() {
			files = append(files, path)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return files, nil
}

// previewExcelDocument 打开 Excel 文件并为每个 sheet 生成预览。
func previewExcelDocument(filePath string) (*PreviewFile, error) {
	f, err := excelize.OpenFile(filePath)
	if err != nil {
		return nil, err
	}

	defer f.Close()

	pf := &PreviewFile{
		FilePath:           filePath,
		SingleFilePreviews: nil,
	}
	for _, sheetName := range f.GetSheetList() {
		sfp, err := parseSheet(f, sheetName)
		if err != nil {
			return nil, err
		}

		pf.SingleFilePreviews = append(pf.SingleFilePreviews, sfp)
	}

	return pf, nil
}

// parseSheet 解析单个 sheet：提取合并单元格、表头（第 1 行）、正文（第 2~20 行）。
func parseSheet(f *excelize.File, sheetName string) (*SingleFilePreview, error) {
	preview := &SingleFilePreview{
		SheetName:   sheetName,
		Header:      make([]*ExcelCell, 0),
		Content:     make([][]*ExcelCell, 0),
		MergedCells: make([]*ExcelCell, 0),
	}
	mcs := make([][][]int, 20)
	mergedCells, err := f.GetMergeCells(sheetName)
	if err != nil {
		return nil, err
	}
	for _, cell := range mergedCells {
		lcol, lrow, err := excelize.CellNameToCoordinates(cell.GetStartAxis())
		if err != nil {
			return nil, err
		}
		if lrow >= 20 {
			continue
		}

		rcol, rrow, err := excelize.CellNameToCoordinates(cell.GetEndAxis())
		if err != nil {
			return nil, err
		}
		preview.MergedCells = append(preview.MergedCells, &ExcelCell{
			Address: cell[0],
			Value:   cell.GetCellValue(),
		})
		mcs[lrow] = append(mcs[lrow], []int{lcol, lrow, rcol, rrow})
	}

	rowIter, err := f.Rows(sheetName)
	if err != nil {
		return nil, err
	}

	i := 0
	for rowIter.Next() && i < 20 {
		values, err := rowIter.Columns()
		if err != nil {
			return nil, err
		}
		var rowValues []*ExcelCell
		for j, val := range values {
			col, row := j+1, i+1
			skip := false
			if r := mcs[i]; len(r) > 0 {
				for _, coverage := range r {
					if col >= coverage[0] && row >= coverage[1] && col <= coverage[2] && row <= coverage[3] {
						skip = true
						break
					}
				}
			}
			if skip {
				continue
			}
			addr, err := excelize.CoordinatesToCellName(col, row)
			if err != nil {
				return nil, err
			}
			rowValues = append(rowValues, &ExcelCell{Address: addr, Value: val})
		}
		if i == 0 {
			preview.Header = rowValues
		} else {
			preview.Content = append(preview.Content, rowValues)
		}
		i++
	}

	return preview, nil
}

// isHiddenFile 判断文件名是否以 '.' 开头（隐藏文件）。
func isHiddenFile(name string) bool {
	return len(name) > 0 && name[0] == '.'
}

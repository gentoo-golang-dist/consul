package discover

import (
	"container/list"

	"github.com/dave/dst"
	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/test/tools/upgrade-test-generator/pkg/common"
	"github.com/hashicorp/consul/test/tools/upgrade-test-generator/pkg/marker"
)

// excludeSearchWords list the words that won't be searched
var excludeSearchWords = map[string]struct{}{
	"run": {}, // there are many functions calling run, so need some cleanup before adding back
}

// FindTests returns a list of all common.FuncDefinition objects from the given store that contain
// test cases for the given test kind.
func FindTestFiles(codeStore *memdb.MemDB, kind common.UnitTestKind) ([]*common.FuncDefinition, error) {
	searchWordQueue := newUniqueQueue()
	for _, word := range kind.SeedFunctions() {
		searchWordQueue.enqueue(word)
	}

	// makeSelectedTestToConvert returns all non-Test caller of funcName
	// It gets all functions calling funcName from the codeStore's call_exprs index.
	// Then if the selected functions is a Go test function, update its
	// ToConvert to True in the codeStore.
	// Otherwise, the function is a caller of funcName.
	makeSelectedTestToConvert := func(funcName string) []string {
		ret := []string{}

		// Create a write transaction
		txn := codeStore.Txn(true)
		it, err := txn.Get(common.TableAllFuncNodes, "call_exprs", funcName)
		if err != nil {
			panic(err)
		}

		for obj := it.Next(); obj != nil; obj = it.Next() {
			p := obj.(*common.FuncDefinition)
			// Uncomment for debug
			// fmt.Printf("  %s;  %s;  %v\n", p.Name, p.FileName, p.CallExprs)

			if p.ToConvert {
				// skip functions that are already marked
				continue
			}

			if p.IsTestFunction {
				// Create a copy of Test Function, set its ToConvert to true
				// and update the codeStore DB
				newP := p.Clone()
				newP.ToConvert = true
				newP.ServerConfig = common.GetUnitTestServerConfigKind(funcName)

				if err := txn.Insert(common.TableAllFuncNodes, newP); err != nil {
					panic(err)
				}
				continue
			}

			if _, ok := excludeSearchWords[p.Name]; ok {
				continue
			}

			ret = append(ret, p.Name)
		}
		// Commit the transaction
		txn.Commit()
		return ret
	}

	// Starting with our seed functions, find all functions that call them
	// and add them to the queue for them to be searched, continue until the
	// queue is empty. As the queue is processed, the codeStore is updated
	// with the ToConvert flag set to true for all test functions that were
	// found in the search. Once the search is done, all the test functions
	// we care about will have ToConvert = true. This is effectively a traversal
	// of call *sites* not necessarily the call *graph* since we aren't executing
	// the code, we're just looking at the AST.
	iteration := 0
	for searchWordQueue.len() != 0 {
		word := searchWordQueue.dequeue()
		newWords := makeSelectedTestToConvert(word)

		for _, newword := range newWords {
			searchWordQueue.enqueue(newword)
		}
		iteration++

		// Uncomment for debugging
		// if iteration > 2 {
		// 	break
		// }
	}

	// new read transaction
	rtxn := codeStore.Txn(false)
	defer rtxn.Abort()
	funcs := []*common.FuncDefinition{}
	it, err := rtxn.Get(common.TableAllFuncNodes, "to_convert", true)
	if err != nil {
		return nil, err
	}
	for obj := it.Next(); obj != nil; obj = it.Next() {
		p := obj.(*common.FuncDefinition)
		funcs = append(funcs, p)
	}
	return funcs, nil
}

// FindMarkers looks in the body of the given dst.FuncDecl for statements with known markers.
// Note: this method takes a dst.FuncDecl because it is assume we will only be looking within the body
// of test function declarations (for now). If we need to look for markers in arbitrary places, we can
// change this to take a dst.Node.
func FindMarkers(fd *dst.FuncDecl) []marker.Marker {
	ret := []marker.Marker{}

	// Look through all of the statements in this function block rather than traversing the AST
	for _, stmt := range fd.Body.List {
		ms := marker.FromNode(stmt)
		if len(ms) > 0 {
			ret = append(ret, ms...)
		}
	}
	return ret
}

// uniqueQueue is a FIFO queue without duplicate elements
type uniqueQueue struct {
	queue   *list.List
	wordmap map[string]struct{}
}

func newUniqueQueue() *uniqueQueue {
	return &uniqueQueue{
		queue:   list.New(),
		wordmap: map[string]struct{}{},
	}
}

func (q *uniqueQueue) enqueue(s string) {
	if _, ok := q.wordmap[s]; ok {
		return
	}

	q.queue.PushBack(s)
	q.wordmap[s] = struct{}{}
}

func (q *uniqueQueue) dequeue() string {
	if q.queue.Len() == 0 {
		return ""
	}

	element := q.queue.Front()
	str := element.Value.(string)
	delete(q.wordmap, str)
	q.queue.Remove(element)
	return str
}

func (q *uniqueQueue) String() string {
	ret := ""
	head := q.queue.Front()
	for head != nil {
		ret += head.Value.(string) + ";"
		head = head.Next()
	}
	return ret
}

func (q *uniqueQueue) len() int {
	return len(q.wordmap)
}

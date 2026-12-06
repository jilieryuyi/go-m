package runtime

import "strconv"

// eagerCompositeFingerprint encodes only eager containers and scalar values.
// It is exact (not a probabilistic hash), preserves M equality's field order,
// and never forces lazy members. Unsupported values use structural equality.
func eagerCompositeFingerprint(value Value) (string,bool) {
	encoded:=make([]byte,0,128)
	var appendValue func(Value,int) bool
	var fingerprintErr error
	var visitedRows int64
	appendLength:=func(n int) { encoded=strconv.AppendInt(encoded,int64(n),10); encoded=append(encoded,':') }
	appendString:=func(s string) { appendLength(len(s)); encoded=append(encoded,s...) }
	appendValue=func(v Value,depth int) bool {
		if depth>maxValueEqualityDepth { return false }
		encoded=append(encoded,byte(v.Kind()))
		switch v.Kind() {
		case KindInvalid,KindNull: return true
		case KindLogical:
			if v.logical { encoded=append(encoded,'1') } else { encoded=append(encoded,'0') }
			return true
		case KindNumber:
			if v.number==nil { return false }; appendString(v.number.RatString()); return true
		case KindText: appendString(v.text); return true
		case KindList:
			if v.lazyList!=nil || v.listRange!=nil || v.listView!=nil || v.listConcat!=nil || v.listZip!=nil || v.listGenerator!=nil { return false }
			appendLength(len(v.list))
			for _,item:=range v.list { if !appendValue(item,depth+1) { return false } }
			return true
		case KindRecord:
			if v.lazyFields!=nil { return false }
			appendLength(len(v.record))
			for _,field:=range v.record { appendString(field.Name); if !appendValue(field.Value,depth+1) { return false } }
			return true
		default: return false
		}
	}
	if !appendValue(value,0) {
		if fingerprintErr != nil { return "",false,fingerprintErr }
		return "",false,nil
	}
